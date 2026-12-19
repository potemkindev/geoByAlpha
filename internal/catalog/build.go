package catalog

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"geo-by-alpha/internal/contract"
	"geo-by-alpha/internal/namekey"
	_ "modernc.org/sqlite"
)

type Metadata = contract.Metadata

type entity struct {
	id                         int64
	code, country, def, ru, en string
	ruRank, enRank             int
}
type place struct {
	entity
	ascii, region, tz, feature string
	population                 int64
	lat, lon                   float64
	aliases                    map[string]struct{}
}

// Build assembles and atomically publishes a self-contained SQLite snapshot.
func Build(ctx context.Context, sourceDir, output string) (m Metadata, err error) {
	m = Metadata{SchemaVersion: SchemaVersion, BuiltAt: time.Now().UTC().Format(time.RFC3339), Source: "GeoNames", SourceURL: "https://www.geonames.org/", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", Sources: map[string]string{}, Excluded: map[string]int{"PPLX": 0, "PPLH": 0, "PPLQ": 0, "PPLW": 0}}
	names := []string{"cities500.zip", "alternateNamesV2.zip", "countryInfo.txt", "admin1CodesASCII.txt"}
	for _, name := range names {
		f, e := os.Open(filepath.Join(sourceDir, name))
		if e != nil {
			return m, fmt.Errorf("open %s: %w", name, e)
		}
		h := sha256.New()
		_, e = io.Copy(h, f)
		closeErr := f.Close()
		if e != nil {
			return m, fmt.Errorf("hash %s: %w", name, e)
		}
		if closeErr != nil {
			return m, closeErr
		}
		m.Sources[name] = hex.EncodeToString(h.Sum(nil))
	}
	countries := map[string]*entity{}
	regions := map[string]*entity{}
	byID := map[int64][]*entity{}
	places := map[int64]*place{}
	addEntity := func(e *entity) { byID[e.id] = append(byID[e.id], e) }
	parseID := func(s string) (int64, error) { return strconv.ParseInt(s, 10, 64) }
	if err = readText(ctx, filepath.Join(sourceDir, "countryInfo.txt"), func(f []string) error {
		if len(f) < 17 {
			return fmt.Errorf("expected at least 17 fields")
		}
		id, e := parseID(f[16])
		if e != nil {
			return e
		}
		c := &entity{id: id, code: f[0], def: f[4]}
		if c.def == "" {
			c.def = c.code
		}
		countries[c.code] = c
		addEntity(c)
		return nil
	}); err != nil {
		return m, err
	}
	if len(countries) == 0 {
		return m, fmt.Errorf("countryInfo.txt: no countries")
	}
	if err = readText(ctx, filepath.Join(sourceDir, "admin1CodesASCII.txt"), func(f []string) error {
		if len(f) < 4 {
			return fmt.Errorf("expected 4 fields")
		}
		id, e := parseID(f[3])
		if e != nil {
			return e
		}
		country, _, ok := strings.Cut(f[0], ".")
		if !ok {
			return fmt.Errorf("invalid region code %q", f[0])
		}
		r := &entity{id: id, code: f[0], country: country, def: f[1]}
		regions[r.code] = r
		addEntity(r)
		return nil
	}); err != nil {
		return m, err
	}
	if len(regions) == 0 {
		return m, fmt.Errorf("admin1CodesASCII.txt: no regions")
	}
	if err = readZip(ctx, filepath.Join(sourceDir, "cities500.zip"), func(f []string) error {
		if len(f) < 19 {
			return fmt.Errorf("expected 19 fields")
		}
		if f[6] != "P" {
			return nil
		}
		if _, ok := m.Excluded[f[7]]; ok {
			m.Excluded[f[7]]++
			return nil
		}
		id, e := parseID(f[0])
		if e != nil {
			return e
		}
		lat, e := strconv.ParseFloat(f[4], 64)
		if e != nil {
			return e
		}
		lon, e := strconv.ParseFloat(f[5], 64)
		if e != nil {
			return e
		}
		pop, e := strconv.ParseInt(f[14], 10, 64)
		if e != nil {
			return e
		}
		p := &place{entity: entity{id: id, country: f[8], def: f[1]}, ascii: f[2], tz: f[17], feature: f[7], population: pop, lat: lat, lon: lon, aliases: map[string]struct{}{}}
		if f[10] != "" {
			code := f[8] + "." + f[10]
			if _, ok := regions[code]; ok {
				p.region = code
			}
		}
		p.aliases[p.def] = struct{}{}
		if p.ascii != "" {
			p.aliases[p.ascii] = struct{}{}
		}
		places[id] = p
		addEntity(&p.entity)
		if _, ok := countries[p.country]; !ok {
			countries[p.country] = &entity{code: p.country, def: p.country}
		}
		return nil
	}); err != nil {
		return m, err
	}
	if len(places) == 0 {
		return m, fmt.Errorf("cities500.zip: no eligible places")
	}
	today := time.Now().UTC().Format("2006-01-02")
	if err = readZip(ctx, filepath.Join(sourceDir, "alternateNamesV2.zip"), func(f []string) error {
		if len(f) < 4 {
			return fmt.Errorf("expected at least 4 fields")
		}
		id, e := parseID(f[1])
		if e != nil {
			return e
		}
		entities := byID[id]
		if len(entities) == 0 {
			return nil
		}
		lang := strings.ToLower(f[2])
		base := strings.SplitN(lang, "-", 2)[0]
		if base != "ru" && base != "en" {
			return nil
		}
		field := func(i int) string {
			if i < len(f) {
				return f[i]
			}
			return ""
		}
		if field(7) == "1" || !active(field(8), field(9), today) || f[3] == "" {
			return nil
		}
		rank := 0
		if field(4) == "1" {
			rank += 2
		}
		if lang == base {
			rank++
		}
		if field(6) != "1" {
			for _, v := range entities {
				if base == "ru" {
					choose(&v.ru, &v.ruRank, f[3], rank)
				} else {
					choose(&v.en, &v.enRank, f[3], rank)
				}
			}
		}
		if p := places[id]; p != nil {
			p.aliases[f[3]] = struct{}{}
		}
		return nil
	}); err != nil {
		return m, err
	}
	tmp, e := os.CreateTemp(filepath.Dir(output), ".geo-*.sqlite")
	if e != nil {
		return m, e
	}
	temp := tmp.Name()
	if e = tmp.Close(); e != nil {
		os.Remove(temp)
		return m, e
	}
	defer os.Remove(temp)
	db, e := sql.Open("sqlite", temp)
	if e != nil {
		return m, e
	}
	db.SetMaxOpenConns(1)
	closed := false
	defer func() {
		if !closed {
			db.Close()
		}
	}()
	if _, e = db.ExecContext(ctx, schema); e != nil {
		return m, e
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return m, e
	}
	defer tx.Rollback()
	insert := func(query string, args ...any) error { _, e := tx.ExecContext(ctx, query, args...); return e }
	for _, c := range countries {
		if e = insert(`INSERT INTO countries VALUES(?,?,?,?)`, c.code, c.def, null(c.ru), null(c.en)); e != nil {
			return m, e
		}
	}
	for _, r := range regions {
		if e = insert(`INSERT INTO regions VALUES(?,?,?,?,?)`, r.code, r.country, r.def, null(r.ru), null(r.en)); e != nil {
			return m, e
		}
	}
	ps, e := tx.PrepareContext(ctx, `INSERT INTO places VALUES(?,?,?,?,?,?,?,?,?,?,?)`)
	if e != nil {
		return m, e
	}
	ns, e := tx.PrepareContext(ctx, `INSERT INTO place_names(geoname_id,name,normalized) VALUES(?,?,?)`)
	if e != nil {
		return m, e
	}
	ids := make([]int64, 0, len(places))
	for id := range places {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		p := places[id]
		if _, e = ps.ExecContext(ctx, p.id, p.country, null(p.region), p.def, null(p.ru), null(p.en), p.population, p.lat, p.lon, null(p.tz), p.feature); e != nil {
			return m, e
		}
		aliases := make([]string, 0, len(p.aliases))
		for a := range p.aliases {
			aliases = append(aliases, a)
		}
		sort.Strings(aliases)
		for _, a := range aliases {
			key := namekey.Normalize(a)
			if key == "" {
				continue
			}
			if _, e = ns.ExecContext(ctx, p.id, a, key); e != nil {
				return m, e
			}
			m.SearchNameCount++
		}
		m.PlaceCount++
	}
	ps.Close()
	ns.Close()
	data, e := json.Marshal(m)
	if e != nil {
		return m, e
	}
	if e = insert(`INSERT INTO metadata VALUES('catalog',?)`, string(data)); e != nil {
		return m, e
	}
	if e = insert(`INSERT INTO place_short_matches(query_key,country_code,population,quality,geoname_id,name_id)
SELECT prefix,country_code,population,quality,geoname_id,name_id FROM (
  SELECT substr(n.normalized,1,2) AS prefix, p.country_code, p.population,
         CASE WHEN length(n.normalized)=2 THEN 0 ELSE 1 END AS quality,
         n.geoname_id,n.name_id,
         row_number() OVER (PARTITION BY substr(n.normalized,1,2),n.geoname_id
           ORDER BY CASE WHEN length(n.normalized)=2 THEN 0 ELSE 1 END, n.name COLLATE BINARY,n.name_id) AS choice
  FROM place_names n JOIN places p ON p.geoname_id=n.geoname_id
  WHERE length(n.normalized)>=2
) WHERE choice=1`); e != nil {
		return m, e
	}
	if e = insert(`INSERT INTO place_names_fts(place_names_fts) VALUES('rebuild')`); e != nil {
		return m, e
	}
	if e = insert(`INSERT INTO place_names_fts(place_names_fts) VALUES('optimize')`); e != nil {
		return m, e
	}
	if e = insert(`CREATE VIRTUAL TABLE temp.fts_terms USING fts5vocab(main,place_names_fts,'row')`); e != nil {
		return m, e
	}
	termRows, e := tx.QueryContext(ctx, `SELECT term FROM temp.fts_terms WHERE doc >= 1200 ORDER BY term`)
	if e != nil {
		return m, e
	}
	var terms []string
	for termRows.Next() {
		var term string
		if e = termRows.Scan(&term); e != nil {
			termRows.Close()
			return m, e
		}
		if namekey.Normalize(term) == term {
			terms = append(terms, term)
		}
	}
	if e = termRows.Err(); e != nil {
		termRows.Close()
		return m, e
	}
	if e = termRows.Close(); e != nil {
		return m, e
	}
	for _, term := range terms {
		phrase := `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
		if e = insert(`INSERT INTO place_short_matches(query_key,country_code,population,quality,geoname_id,name_id)
SELECT ?,country_code,population,quality,geoname_id,name_id FROM (
 SELECT p.country_code,p.population,n.geoname_id,n.name_id,
  CASE WHEN n.normalized=? THEN 0 WHEN substr(n.normalized,1,length(?))=? THEN 1 ELSE 2 END AS quality,
  row_number() OVER (PARTITION BY n.geoname_id ORDER BY
   CASE WHEN n.normalized=? THEN 0 WHEN substr(n.normalized,1,length(?))=? THEN 1 ELSE 2 END,
   n.name COLLATE BINARY,n.name_id) AS choice
 FROM place_names_fts JOIN place_names n ON n.name_id=place_names_fts.rowid JOIN places p ON p.geoname_id=n.geoname_id
 WHERE place_names_fts MATCH ?
) WHERE choice=1`, term, term, term, term, term, term, term, phrase); e != nil {
			return m, e
		}
		if e = insert(`INSERT INTO place_projected_trigrams(query_key) VALUES(?)`, term); e != nil {
			return m, e
		}
	}
	if e = insert(`ANALYZE`); e != nil {
		return m, e
	}
	if e = insert(`INSERT INTO place_names_fts(place_names_fts,rank) VALUES('integrity-check',1)`); e != nil {
		return m, e
	}
	if e = tx.Commit(); e != nil {
		return m, e
	}
	var integrity string
	if e = db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); e != nil {
		return m, e
	}
	if integrity != "ok" {
		return m, fmt.Errorf("SQLite integrity check: %s", integrity)
	}
	if e = db.Close(); e != nil {
		return m, e
	}
	closed = true
	if e = os.Rename(temp, output); e != nil {
		return m, e
	}
	return m, nil
}
func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}
func choose(dst *string, oldRank *int, value string, rank int) {
	if *dst == "" || rank > *oldRank || (rank == *oldRank && value < *dst) {
		*dst = value
		*oldRank = rank
	}
}
func active(from, to, today string) bool { // Partial GeoNames dates are inclusive ranges.
	normalize := func(s string, end bool) (string, bool) {
		if s == "" {
			return "", true
		}
		switch len(s) {
		case 4:
			if end {
				s += "-12-31"
			} else {
				s += "-01-01"
			}
		case 7:
			if end {
				t, e := time.Parse("2006-01", s)
				if e != nil {
					return "", false
				}
				s = t.AddDate(0, 1, -1).Format("2006-01-02")
			} else {
				s += "-01"
			}
		case 10:
		default:
			return "", false
		}
		_, e := time.Parse("2006-01-02", s)
		return s, e == nil
	}
	f, ok := normalize(from, false)
	if !ok {
		return false
	}
	t, ok := normalize(to, true)
	return ok && (f == "" || f <= today) && (t == "" || t >= today)
}
func readText(ctx context.Context, path string, fn func([]string) error) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return scan(ctx, path, f, fn)
}
func readZip(ctx context.Context, path string, fn func([]string) error) error {
	z, e := zip.OpenReader(path)
	if e != nil {
		return e
	}
	defer z.Close()
	wanted := strings.TrimSuffix(filepath.Base(path), ".zip") + ".txt"
	for _, f := range z.File {
		if filepath.Base(f.Name) == wanted {
			r, e := f.Open()
			if e != nil {
				return e
			}
			defer r.Close()
			return scan(ctx, path, r, fn)
		}
	}
	return fmt.Errorf("%s: missing %s", path, wanted)
}
func scan(ctx context.Context, path string, r io.Reader, fn func([]string) error) error {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64*1024), 4*1024*1024)
	line := 0
	for s.Scan() {
		line++
		if e := ctx.Err(); e != nil {
			return e
		}
		text := strings.TrimSuffix(s.Text(), "\r")
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		if e := fn(strings.Split(text, "\t")); e != nil {
			return fmt.Errorf("%s:%d: %w", path, line, e)
		}
	}
	return s.Err()
}
