package catalog

const SchemaVersion = 1

const schema = `
PRAGMA user_version=1;
CREATE TABLE metadata(key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE countries(code TEXT PRIMARY KEY, name_default TEXT NOT NULL, name_ru TEXT, name_en TEXT);
CREATE TABLE regions(code TEXT PRIMARY KEY, country_code TEXT NOT NULL, name_default TEXT NOT NULL, name_ru TEXT, name_en TEXT);
CREATE TABLE places(geoname_id INTEGER PRIMARY KEY, country_code TEXT NOT NULL, region_code TEXT, name_default TEXT NOT NULL, name_ru TEXT, name_en TEXT, population INTEGER NOT NULL, latitude REAL NOT NULL, longitude REAL NOT NULL, timezone TEXT, feature_code TEXT NOT NULL);
CREATE TABLE place_names(name_id INTEGER PRIMARY KEY, geoname_id INTEGER NOT NULL, name TEXT NOT NULL, normalized TEXT NOT NULL COLLATE BINARY);
CREATE TABLE place_short_matches(query_key TEXT COLLATE BINARY NOT NULL, country_code TEXT NOT NULL, population INTEGER NOT NULL, quality INTEGER NOT NULL, geoname_id INTEGER NOT NULL, name_id INTEGER NOT NULL, PRIMARY KEY(query_key, geoname_id)) WITHOUT ROWID;
CREATE INDEX place_short_matches_country ON place_short_matches(query_key, country_code, population DESC, quality, geoname_id);
CREATE INDEX place_short_matches_world ON place_short_matches(query_key, population DESC, quality, geoname_id, country_code);
CREATE TABLE place_projected_trigrams(query_key TEXT PRIMARY KEY) WITHOUT ROWID;
CREATE VIRTUAL TABLE place_names_fts USING fts5(normalized, content='place_names', content_rowid='name_id', tokenize='trigram case_sensitive 1');
`
