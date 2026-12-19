# Embedded builds

**English** · [Русский](embedded.md) · [Project README](../README.md)

An embedded build includes the GeoNames catalog in the Go executable. At runtime it needs only the executable. It uses the same [HTTP API and configuration](api.md) as the SQLite server. Start with the SQLite catalog from the [quick start](../README.md#quick-start).

| Server | Default address without TOML | Search |
| --- | --- | --- |
| `geo-by-alpha` | `127.0.0.1:8080` | Full-name prefix at two characters, substring from three |
| `geo-by-alpha-embedded` | `127.0.0.1:8081` | Same matching as SQLite |
| `geo-by-alpha-embedded-prefix` | `127.0.0.1:8082` | Prefix of any word from two characters |

## Substring build

From the repository root, export the catalog and build with the `geo_embedded_data` tag.

```sh
go run -buildvcs=false ./cmd/geo-snapshot \
  --sqlite data/geo.sqlite --output cmd/geo-by-alpha-embedded/catalog.snapshot
CGO_ENABLED=0 go build -buildvcs=false -trimpath -tags geo_embedded_data \
  -o bin/geo-by-alpha-embedded ./cmd/geo-by-alpha-embedded
./bin/geo-by-alpha-embedded serve
```

## Word-prefix build

The word-prefix mode matches from the start of any word in a primary or alternative name. Spaces and hyphens mark word boundaries, so `new yo` matches New York and `Пете` matches Санкт-Петербург.

```sh
go run -buildvcs=false ./cmd/geo-snapshot --mode word-prefix \
  --sqlite data/geo.sqlite --output cmd/geo-by-alpha-embedded/words.snapshot
CGO_ENABLED=0 go build -buildvcs=false -trimpath -tags geo_word_prefix \
  -o bin/geo-by-alpha-embedded-prefix ./cmd/geo-by-alpha-embedded
./bin/geo-by-alpha-embedded-prefix serve
```

```sh
curl -fsS --get http://127.0.0.1:8082/v1/search --data-urlencode 'q=Пете'
```

## Configuration and updates

Both binaries accept `serve --config FILE` for HTTP, search, and ranking settings. When you pass the SQLite example config, both use its `http.listen` value of `127.0.0.1:8080`. Use `--listen` to override it when running the servers side by side.

The `version` command and `GET /v1/meta` expose the same snapshot metadata, including `engine`, `format_version`, and `snapshot_id`. The substring build reports `go-embedded` and format 1. The word-prefix build reports `go-embedded-word-prefix` and format 2. `snapshot_id` is a SHA-256 digest derived from the sorted input filenames and their SHA-256 hashes, so both modes share it when built from the same source files.

To update an embedded server, build a new SQLite catalog, export the relevant snapshot from it, and compile a new executable with the same tag. Check the new binary with the `version` command before switching. Keep the previous binary if you need to roll back.

## Compare locally

On Linux with Python 3, build all three servers using the same SQLite catalog. Then run the comparison scripts from the repository root.

```sh
python3 scripts/compare-engines.py
python3 scripts/compare-word-prefix.py
```

Earlier benchmark notes (in Russian) are available for [SQLite](verification.md), [SQLite versus embedded substring](embedded-comparison.md), and [word-prefix search](word-prefix.md).
