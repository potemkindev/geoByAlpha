// Package geoalpha reads a prepared, read-only GeoNames snapshot.
package geoalpha

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	"geo-by-alpha/internal/catalog"
	"geo-by-alpha/internal/contract"
	_ "modernc.org/sqlite"
)

var ErrInvalidRequest = contract.ErrInvalidRequest
var ErrNotFound = contract.ErrNotFound

type Metadata = contract.Metadata
type Options = contract.Options
type Place = contract.Place

func DefaultOptions() Options { return contract.DefaultOptions() }

type Index struct {
	db                *sql.DB
	opts              Options
	metadata          Metadata
	projectedTrigrams map[string]bool
}

// Open opens a snapshot in read-only mode. Restart callers with the new path after updating a snapshot.
func Open(ctx context.Context, path string, opts Options) (*Index, error) {
	if path == "" {
		return nil, fmt.Errorf("open index: empty path")
	}
	if err := contract.ValidateOptions(opts); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: abs, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Index, error) { db.Close(); return nil, fmt.Errorf("open index: %w", err) }
	var version int
	if err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fail(err)
	}
	if version != catalog.SchemaVersion {
		return fail(fmt.Errorf("unsupported schema version %d", version))
	}
	var raw string
	if err = db.QueryRowContext(ctx, "SELECT value FROM metadata WHERE key = 'catalog'").Scan(&raw); err != nil {
		return fail(err)
	}
	var meta Metadata
	if err = json.Unmarshal([]byte(raw), &meta); err != nil {
		return fail(err)
	}
	if meta.SchemaVersion != catalog.SchemaVersion {
		return fail(fmt.Errorf("unsupported metadata schema version %d", meta.SchemaVersion))
	}
	opts.CISCountryCodes = append([]string(nil), opts.CISCountryCodes...)
	var searchTables int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('place_short_matches', 'place_projected_trigrams', 'place_names_fts')`).Scan(&searchTables); err != nil {
		return fail(err)
	}
	if searchTables != 3 {
		return fail(errors.New("missing required search tables"))
	}
	projected := make(map[string]bool)
	rows, err := db.QueryContext(ctx, "SELECT query_key FROM place_projected_trigrams")
	if err != nil {
		return fail(err)
	}
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			rows.Close()
			return fail(err)
		}
		projected[key] = true
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return fail(err)
	}
	if err = rows.Close(); err != nil {
		return fail(err)
	}
	idx := &Index{db: db, opts: opts, metadata: meta, projectedTrigrams: projected}
	if err = idx.Ready(ctx); err != nil {
		return fail(err)
	}
	return idx, nil
}
func (i *Index) Close() error       { return i.db.Close() }
func (i *Index) Metadata() Metadata { return i.metadata.Clone() }
func (i *Index) Ready(ctx context.Context) error {
	var n int
	return i.db.QueryRowContext(ctx, "SELECT count(*) FROM places WHERE geoname_id = -1").Scan(&n)
}

const placeColumns = `p.geoname_id, CASE WHEN ?='ru' THEN COALESCE(NULLIF(p.name_ru,''),p.name_default) ELSE COALESCE(NULLIF(p.name_en,''),p.name_default) END, p.country_code, CASE WHEN ?='ru' THEN COALESCE(NULLIF(c.name_ru,''),c.name_default,p.country_code) ELSE COALESCE(NULLIF(c.name_en,''),c.name_default,p.country_code) END, NULLIF(p.region_code,''), CASE WHEN ?='ru' THEN COALESCE(NULLIF(r.name_ru,''),r.name_default) ELSE COALESCE(NULLIF(r.name_en,''),r.name_default) END, p.latitude,p.longitude,NULLIF(p.timezone,''),p.population,p.feature_code`
const joins = ` FROM places p LEFT JOIN countries c ON c.code=p.country_code LEFT JOIN regions r ON r.code=p.region_code `

type rowScanner interface{ Scan(...any) error }

func scanPlace(row rowScanner, matched bool) (Place, error) {
	var p Place
	var m sql.NullString
	args := []any{&p.GeonameID, &p.Name, &p.CountryCode, &p.CountryName, &p.RegionCode, &p.RegionName, &p.Latitude, &p.Longitude, &p.Timezone, &p.Population, &p.FeatureCode}
	if matched {
		args = append(args, &m)
	}
	err := row.Scan(args...)
	p.MatchedName = m.String
	return p, err
}
func (i *Index) Place(ctx context.Context, id int64, lang string) (Place, error) {
	if id <= 0 || !contract.ValidLanguage(lang) {
		return Place{}, fmt.Errorf("%w: id or language", ErrInvalidRequest)
	}
	if lang == "" {
		lang = "en"
	}
	p, err := scanPlace(i.db.QueryRowContext(ctx, "SELECT "+placeColumns+joins+"WHERE p.geoname_id=?", lang, lang, lang, id), false)
	if errors.Is(err, sql.ErrNoRows) {
		return Place{}, ErrNotFound
	}
	return p, err
}
