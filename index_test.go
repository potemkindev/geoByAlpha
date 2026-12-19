package geoalpha

import (
	"context"
	"database/sql"
	"errors"
	_ "modernc.org/sqlite"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "catalog.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := `PRAGMA user_version=1;
 CREATE TABLE metadata(key TEXT PRIMARY KEY,value TEXT NOT NULL);
 INSERT INTO metadata VALUES('catalog','{"schema_version":1,"sources":{"x":"original"},"excluded":{"PPLX":2}}');
 CREATE TABLE countries(code TEXT PRIMARY KEY,name_default TEXT,name_ru TEXT,name_en TEXT);
 CREATE TABLE regions(code TEXT PRIMARY KEY,country_code TEXT,name_default TEXT,name_ru TEXT,name_en TEXT);
 CREATE TABLE places(geoname_id INTEGER PRIMARY KEY,country_code TEXT,region_code TEXT,name_default TEXT,name_ru TEXT,name_en TEXT,population INTEGER,latitude REAL,longitude REAL,timezone TEXT,feature_code TEXT);
 CREATE TABLE place_names(name_id INTEGER PRIMARY KEY,geoname_id INTEGER,name TEXT,normalized TEXT COLLATE BINARY);
 CREATE INDEX place_names_prefix ON place_names(normalized,geoname_id);
 CREATE VIRTUAL TABLE place_names_fts USING fts5(normalized,content='place_names',content_rowid='name_id',tokenize='trigram case_sensitive 1');
 INSERT INTO countries VALUES('RU','Russia','Россия','Russia'),('KZ','Kazakhstan','Казахстан','Kazakhstan'),('US','USA','США','USA');
 INSERT INTO regions VALUES('RU.1','RU','Region','Область','Region');
 INSERT INTO places VALUES(1,'RU','RU.1','Vladivostok','Владивосток','Vladivostok',600,1,2,'Asia/Vladivostok','PPL'),(2,'KZ',NULL,'Vlad','Влад','Vlad',1000,3,4,NULL,'PPL'),(3,'US',NULL,'Vlad','Влад','Vlad',2000,5,6,NULL,'PPL');
 INSERT INTO place_names VALUES(1,1,'Vladivostok','vladivostok'),(2,1,'Владивосток','владивосток'),(3,1,'Vlad','vlad'),(4,2,'Vlad','vlad'),(5,3,'Vlad','vlad'),(6,1,'A"B city','a"b city');
 INSERT INTO place_names_fts(place_names_fts) VALUES('rebuild');
 CREATE TABLE place_short_matches(query_key TEXT COLLATE BINARY NOT NULL,country_code TEXT NOT NULL,population INTEGER NOT NULL,quality INTEGER NOT NULL,geoname_id INTEGER NOT NULL,name_id INTEGER NOT NULL,PRIMARY KEY(query_key,geoname_id)) WITHOUT ROWID;
 CREATE INDEX place_short_matches_country ON place_short_matches(query_key,country_code,population DESC,quality,geoname_id);
 CREATE INDEX place_short_matches_world ON place_short_matches(query_key,population DESC,quality,geoname_id,country_code);
 CREATE TABLE place_projected_trigrams(query_key TEXT PRIMARY KEY) WITHOUT ROWID;
 INSERT INTO place_projected_trigrams VALUES('lad');
 INSERT INTO place_short_matches VALUES('lad','RU',600,2,1,1),('vl','RU',600,1,1,1),('vl','KZ',1000,1,2,4),('vl','US',2000,1,3,5),('вл','RU',600,1,1,2);
`
	if _, err = db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestSearchRankingAndLocalization(t *testing.T) {
	ctx := context.Background()
	idx, err := Open(ctx, fixture(t), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	got, err := idx.Search(ctx, SearchRequest{Query: "vl", Language: "ru", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].GeonameID != 1 || got[1].GeonameID != 2 || got[0].Name != "Владивосток" || got[0].CountryName != "Россия" || got[0].RegionName == nil || *got[0].RegionName != "Область" {
		t.Fatalf("unexpected results: %+v", got)
	}
	got, err = idx.Search(ctx, SearchRequest{Query: "divos"})
	if err != nil || len(got) != 1 || got[0].GeonameID != 1 {
		t.Fatalf("substring: %+v %v", got, err)
	}
	got, err = idx.Search(ctx, SearchRequest{Query: `a"b`, Country: "RU"})
	if err != nil || len(got) != 1 {
		t.Fatalf("literal: %+v %v", got, err)
	}
	got, err = idx.Search(ctx, SearchRequest{Query: "vlad", Country: "US"})
	if err != nil || len(got) != 1 || got[0].GeonameID != 3 {
		t.Fatalf("country: %+v %v", got, err)
	}
	if _, err = idx.Place(ctx, 999, "en"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err = idx.Search(ctx, SearchRequest{Query: "x"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("short: %v", err)
	}
}

func TestPlaceWithoutCountryOrRegionReference(t *testing.T) {
	ctx := context.Background()
	path := fixture(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO places VALUES(4,'ZZ',NULL,'Unknown',NULL,NULL,1,1,2,NULL,'PPL')`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	idx, err := Open(ctx, path, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	p, err := idx.Place(ctx, 4, "")
	if err != nil || p.CountryName != "ZZ" || p.RegionName != nil || p.Timezone != nil {
		t.Fatalf("place: %+v; %v", p, err)
	}
}

func TestSearchValidationAndConfigurableCountryPriority(t *testing.T) {
	ctx := context.Background()
	opts := DefaultOptions()
	opts.HomeCountry = "KZ"
	opts.CISCountryCodes = []string{"KZ", "US"}
	idx, err := Open(ctx, fixture(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	got, err := idx.Search(ctx, SearchRequest{Query: "vl"})
	if err != nil || len(got) != 3 || got[0].GeonameID != 2 || got[1].GeonameID != 3 || got[2].GeonameID != 1 {
		t.Fatalf("priority: %+v; %v", got, err)
	}
	got, err = idx.Search(ctx, SearchRequest{Query: "vl", Country: "US"})
	if err != nil || len(got) != 1 || got[0].GeonameID != 3 {
		t.Fatalf("short country filter: %+v %v", got, err)
	}
	for _, req := range []SearchRequest{{Query: "vlad", Country: "ru"}, {Query: "vlad", Language: "fr"}, {Query: "vlad", Limit: -1}, {Query: "vlad", Limit: 51}, {Query: "v"}, {Query: strings.Repeat("x", 81)}} {
		if _, err = idx.Search(ctx, req); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("request %+v: %v", req, err)
		}
	}
	got, err = idx.Search(ctx, SearchRequest{Query: "%_"})
	if err != nil || len(got) != 0 {
		t.Fatalf("literal prefix: %+v; %v", got, err)
	}
}

func TestPublicInputsAndMetadataAreIsolated(t *testing.T) {
	ctx := context.Background()
	opts := DefaultOptions()
	opts.CISCountryCodes = []string{"KZ"}
	idx, err := Open(ctx, fixture(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	opts.CISCountryCodes[0] = "US"
	got, err := idx.Search(ctx, SearchRequest{Query: "vlad"})
	if err != nil || len(got) != 3 || got[1].GeonameID != 2 {
		t.Fatalf("mutated options: %+v %v", got, err)
	}
	meta := idx.Metadata()
	meta.Sources["x"] = "changed"
	meta.Excluded["PPLX"] = 99
	meta = idx.Metadata()
	if meta.Sources["x"] != "original" || meta.Excluded["PPLX"] != 2 {
		t.Fatalf("mutated metadata: %+v", meta)
	}
	for _, q := range []string{"ab\x00c", string([]byte{'a', 'b', 0xff})} {
		if _, err = idx.Search(ctx, SearchRequest{Query: q}); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("invalid query %q: %v", q, err)
		}
	}
}

func TestTwoCharacterSearchUsesPrecomputedPrefixes(t *testing.T) {
	ctx := context.Background()
	idx, err := Open(ctx, fixture(t), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	got, err := idx.Search(ctx, SearchRequest{Query: "vl"})
	if err != nil || len(got) != 3 || got[0].MatchedName != "Vladivostok" {
		t.Fatalf("projection alias: %+v %v", got, err)
	}
}

func TestOpenRejectsMissingSearchTables(t *testing.T) {
	for _, table := range []string{"place_short_matches", "place_projected_trigrams", "place_names_fts"} {
		t.Run(table, func(t *testing.T) {
			path := fixture(t)
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec("DROP TABLE " + table); err != nil {
				t.Fatal(err)
			}
			db.Close()
			idx, err := Open(context.Background(), path, DefaultOptions())
			if err == nil {
				idx.Close()
				t.Fatalf("opened snapshot missing %s", table)
			}
		})
	}
}

func TestProjectedTrigramAndOrdinaryTrigram(t *testing.T) {
	ctx := context.Background()
	idx, err := Open(ctx, fixture(t), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	projected, err := idx.Search(ctx, SearchRequest{Query: "lad"})
	if err != nil || len(projected) != 1 || projected[0].MatchedName != "Vladivostok" {
		t.Fatalf("projected substring: %+v %v", projected, err)
	}
	ordinary, err := idx.Search(ctx, SearchRequest{Query: "div"})
	if err != nil || len(ordinary) != 1 || ordinary[0].GeonameID != 1 {
		t.Fatalf("ordinary substring: %+v %v", ordinary, err)
	}
}
