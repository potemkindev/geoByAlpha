package geoalpha

import (
	"context"
	"strings"

	"geo-by-alpha/internal/contract"
)

type SearchRequest = contract.SearchRequest

func (i *Index) Search(ctx context.Context, req SearchRequest) ([]Place, error) {
	q, n, lang, limit, err := contract.PrepareSearch(i.opts, req)
	if err != nil {
		return nil, err
	}
	if n == 2 || (n == 3 && i.projectedTrigrams[q]) {
		return i.searchShort(ctx, q, lang, req.Country, limit)
	}
	var source string
	var args []any
	source = `SELECT pn.geoname_id,pn.name,pn.normalized FROM place_names_fts f JOIN place_names pn ON pn.name_id=f.rowid WHERE place_names_fts MATCH ?`
	args = append(args, `"`+strings.ReplaceAll(q, `"`, `""`)+`"`)
	// Rank aliases first, then apply the global limit before loading labels.
	query := `WITH matches AS (` + source + `),
 scored AS (
   SELECT geoname_id, name,
     CASE WHEN normalized = ? THEN 0
          WHEN substr(normalized, 1, length(?)) = ? THEN 1
          ELSE 2 END AS quality
   FROM matches
 ), ranked AS (
   SELECT *, ROW_NUMBER() OVER (
     PARTITION BY geoname_id ORDER BY quality, name COLLATE BINARY
   ) AS rn FROM scored
 ), candidates AS (
   SELECT p.geoname_id, p.population, ranked.name, ranked.quality,
     CASE WHEN p.country_code = ? THEN 0`
	args = append(args, q, q, q, i.opts.HomeCountry)
	if len(i.opts.CISCountryCodes) > 0 {
		query += ` WHEN p.country_code IN (` + strings.TrimRight(strings.Repeat("?,", len(i.opts.CISCountryCodes)), ",") + `) THEN 1`
		for _, c := range i.opts.CISCountryCodes {
			args = append(args, c)
		}
	}
	query += ` ELSE 2 END AS country_group
   FROM ranked JOIN places p ON p.geoname_id = ranked.geoname_id
   WHERE ranked.rn = 1 AND (? = '' OR p.country_code = ?)
 ), top_places AS (
   SELECT * FROM candidates
   ORDER BY country_group, population DESC, quality, geoname_id
   LIMIT ?
 ) SELECT ` + placeColumns + `, top_places.name` + joins + `
 JOIN top_places ON top_places.geoname_id = p.geoname_id
 ORDER BY top_places.country_group, top_places.population DESC,
          top_places.quality, top_places.geoname_id`
	args = append(args, req.Country, req.Country, limit, lang, lang, lang)
	rows, err := i.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Place, 0)
	for rows.Next() {
		p, err := scanPlace(rows, true)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// searchShort takes ordered IDs from the materialized prefix indexes before
// resolving names and localized labels. Each group observes the remaining limit.
func (i *Index) searchShort(ctx context.Context, prefix, lang, country string, limit int) ([]Place, error) {
	type hit struct{ id, nameID int64 }
	hits := make([]hit, 0, limit)
	fetch := func(condition, index string, values ...any) error {
		if len(hits) >= limit {
			return nil
		}
		query := `SELECT geoname_id, name_id FROM place_short_matches INDEXED BY ` + index + ` WHERE query_key = ? AND ` + condition + ` ORDER BY population DESC, quality, geoname_id LIMIT ?`
		args := []any{prefix}
		args = append(args, values...)
		args = append(args, limit-len(hits))
		rows, err := i.db.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var h hit
			if err = rows.Scan(&h.id, &h.nameID); err != nil {
				return err
			}
			hits = append(hits, h)
		}
		return rows.Err()
	}
	if country != "" {
		if err := fetch(`country_code = ?`, "place_short_matches_country", country); err != nil {
			return nil, err
		}
	} else {
		if err := fetch(`country_code = ?`, "place_short_matches_country", i.opts.HomeCountry); err != nil {
			return nil, err
		}
		excluded := []string{i.opts.HomeCountry}
		seen := map[string]bool{i.opts.HomeCountry: true}
		var cis []string
		for _, c := range i.opts.CISCountryCodes {
			if !seen[c] {
				cis = append(cis, c)
				excluded = append(excluded, c)
				seen[c] = true
			}
		}
		placeholders := func(n int) string { return strings.TrimRight(strings.Repeat("?,", n), ",") }
		if len(cis) > 0 {
			values := make([]any, len(cis))
			for j, c := range cis {
				values[j] = c
			}
			if err := fetch(`country_code IN (`+placeholders(len(cis))+`)`, "place_short_matches_country", values...); err != nil {
				return nil, err
			}
		}
		values := make([]any, len(excluded))
		for j, c := range excluded {
			values[j] = c
		}
		if err := fetch(`country_code NOT IN (`+placeholders(len(excluded))+`)`, "place_short_matches_world", values...); err != nil {
			return nil, err
		}
	}
	if len(hits) == 0 {
		return []Place{}, nil
	}
	// Use name IDs selected by the projection, and restore the group ordering in Go.
	placeholders := strings.TrimRight(strings.Repeat("?,", len(hits)), ",")
	args := []any{lang, lang, lang}
	for _, h := range hits {
		args = append(args, h.nameID)
	}
	query := `SELECT ` + placeColumns + `, pn.name` + joins + ` JOIN place_names pn ON pn.geoname_id=p.geoname_id WHERE pn.name_id IN (` + placeholders + `)`
	rows, err := i.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := make(map[int64]Place, len(hits))
	for rows.Next() {
		p, err := scanPlace(rows, true)
		if err != nil {
			return nil, err
		}
		byID[p.GeonameID] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Place, 0, len(hits))
	for _, h := range hits {
		if p, ok := byID[h.id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}
