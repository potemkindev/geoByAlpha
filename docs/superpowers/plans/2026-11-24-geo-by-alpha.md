# geo-by-alpha Implementation Plan

> **For agentic workers:** Use test-driven development for each component. Work may proceed in parallel across disjoint files once interfaces are fixed.

**Goal**  
Build a self-hostable HTTP API and Go library for bilingual GeoNames autocomplete and place lookup.

**Architecture**  
An offline importer takes four local GeoNames files and publishes a versioned, read-only SQLite snapshot. The Go library opens the snapshot and ranks SQL results. The HTTP service and direct Go callers share that library.

**Tech stack**  
Go, `database/sql`, pure-Go `modernc.org/sqlite`, FTS5, Unicode normalization, `net/http`, TOML.

**Spec**  
[Design](../specs/2026-11-24-geo-by-alpha-design.md)

## Global constraints

- Store the project in `/var/projects/geo-by-alpha`. Use `geo-by-alpha` as the local Go module path until a public repository path is available.
- Include `cities500.zip`, `alternateNamesV2.zip`, `countryInfo.txt` and `admin1CodesASCII.txt` as local build inputs. Distribute the server and ready-to-read snapshot.
- Preserve original names for display. Normalization uses Unicode NFKC, case folding, whitespace collapsing, and `ё` → `е`. Query length counts Unicode characters after normalization. Two-character searches use the prefix index. Longer searches use literal FTS5 trigram phrases.
- Rank country groups first, population descending second, quality of match third, ID ascending last. Rank the match for each place before finding the top results. Write country configuration outside the index.
- Execute automated and local HTTP checks. Git commits, publishing and browser checks require their respective user authorization.

## Review focus

- Missing build input or failure before atomic publication.
- Locale-specific display after deduplication, including different names with the same normalized key and places without a translation.
- Broad two-character queries, mixed geographic groups, country filters, and ties around the limit.
- Quotation marks and SQL or FTS pattern characters in a literal query.
- Health, metadata, malformed or short queries, and missing IDs through the same service entry point as production.

## Task 1. Index importer

**Files** `internal/catalog/build.go`, `schema.go`, `build_test.go`, `internal/namekey/namekey.go`.

**Interfaces**

- `catalog.Build(ctx context.Context, sourceDir, output string) (catalog.Metadata, error)`
- `namekey.Normalize(value string) string`
- `catalog.SchemaVersion = 1`. File metadata table `metadata(key TEXT PRIMARY KEY, value TEXT NOT NULL)` contains key `catalog` with `catalog.Metadata` as JSON. Required fields are schema version, built-at, source, source URL, license, license URL, source SHA-256 by filename, number of places and names, excluded counts by code.
- `places(geoname_id INTEGER PRIMARY KEY, country_code, region_code, name_default, name_ru, name_en, population, latitude, longitude, timezone, feature_code)`.
- `countries(code PRIMARY KEY, name_default, name_ru, name_en)`. `regions(code PRIMARY KEY, country_code, name_default, name_ru, name_en)`. Region codes are fully qualified, e.g. `RU.83`.
- `place_names(name_id INTEGER PRIMARY KEY, geoname_id, name, normalized TEXT COLLATE BINARY)`. Table `place_names_fts` uses external content linked by `name_id` and `trigram case_sensitive 1`. Materialize the best alias per query key and place ID in `place_short_matches`. Include two-character prefixes and three-character FTS keys with at least 1,200 candidate names. Store projected trigrams in `place_projected_trigrams`.

- [x] Start with a temporary four-file fixture and a test that checks excluded codes, preferred localized names, normalized aliases, SHA-256, FTS5 contents, and a failed build preserving the previous file. Confirm failure before implementation.
- [x] Stream either GeoNames ZIP member without extraction. Skip the four excluded codes. Resolve localized records by GeoNames ID for each entity. Prefer GeoNames preferred forms, exact `ru` or `en` locale, then deterministic tie break. Exclude histories and names with inactive date ranges.
- [x] Use a temporary database in the output directory, create indexes in one build, check database integrity, run FTS external-content integrity check and publish by rename after closing the temporary database.
- [x] Run importer tests and build the full data snapshot to `data/geo.sqlite`.

## Task 2. Go index reader

**Files** `index.go`, `search.go`, `index_test.go`. Public package `geoalpha`.

**Interfaces**

- `geoalpha.Open(ctx context.Context, path string, opts geoalpha.Options) (*geoalpha.Index, error)`. `DefaultOptions() Options`, with `HomeCountry string`, `CISCountryCodes []string`, `DefaultLimit int`, `MaxLimit int`, `MaxQueryChars int`.
- `(*Index).Search(ctx context.Context, req SearchRequest) ([]Place, error)`, with `Query, Language, Country string` and `Limit int`. A zero limit means configured default.
- `(*Index).Place(ctx context.Context, id int64, lang string) (Place, error)`, `(*Index).Metadata() Metadata`, `(*Index).Ready(ctx context.Context) error`, `(*Index).Close() error`.
- `ErrInvalidRequest` and `ErrNotFound` are sentinel errors. `Place` uses the JSON fields in the design. The HTTP service uses `errors.Is`.

- [x] Write fixture-based tests for two-symbol prefix, literal substring, duplicates, group precedence and limits, language selection, exact country filter, and absent IDs. Confirm test failures first.
- [x] Open SQLite with `mode=ro` and check snapshot metadata and schema. Use bound parameters to read ranked groups from the materialized B-tree. Use an escaped FTS phrase for queries outside the projection. Deduplicate by place ID before limit. Localize only fields in the final results.
- [x] Run the unit tests and verify the indexed query plans on the full data snapshot.

## Task 3. HTTP and distribution

**Files** `internal/service/http.go`, `internal/service/config.go`, their tests, `cmd/geo-by-alpha/main.go`, `config.example.toml`, `README.md`, `LICENSE`, `ATTRIBUTION.md`, `.gitignore`.

- [x] Write tests for the search, lookup, health and metadata endpoints, TOML defaults and explicit configuration. Confirm test failures first.
- [x] Wire `geo-by-alpha build --source-dir DIR --output FILE` and `geo-by-alpha serve --config FILE`. HTTP defaults to `127.0.0.1:8080`, with a 200 ms query timeout, default limit 10, max limit 50 and max query length 80. The search response is a JSON object with `results`. Errors have a stable JSON code. The service uses a graceful shutdown.
- [x] Document local Go import, build and self-host instructions, attribution and public HTTPS/rate limiting via reverse proxy. Package the four raw inputs under `data/source`, generated index under `data`, and local binary under `bin`. Ignore these generated inputs and artifacts in Git.
- [x] Run `go test ./...`, `go vet ./...`, build the binary and run local HTTP integration against the full index. Exercise RU/EN, prefix and substring, meta and lookup, 400/404 and health. Measure warm p95 with the specified queries, throughput context, startup, memory and index size. Put verified files in `/var/projects/geo-by-alpha`.
