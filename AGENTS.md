# geo-by-alpha agent guide

This repository provides GeoNames place autocomplete through a self-hosted HTTP API and a Go library.

## Integrating into another application

1. Read the integration guide for the implementation sequence and acceptance checks. [English](docs/agent-integration.md) · [Русский](docs/agent-integration.ru.md)
2. Locate the application's existing location search, selection, and persistence code. Confirm the search behavior and catalog variant before wiring the client. [HTTP contract](docs/api.md) · [Server variants](docs/embedded.en.md)
3. Use `geoname_id` as the place identifier and `name` as the display label. Preserve the service's result order and handle nullable place fields and empty results explicitly.

## Working in this repository

| Area | Source |
| --- | --- |
| HTTP routes, status codes, and TOML | [internal/service](internal/service/) |
| Shared types, defaults, and input validation | [internal/contract/contract.go](internal/contract/contract.go) |
| SQLite library and search | [index.go](index.go) · [search.go](search.go) |
| GeoNames import and SQLite catalog | [internal/catalog](internal/catalog/) |
| Snapshot export and embedded search | [cmd/geo-snapshot](cmd/geo-snapshot/) · [embedded](embedded/) |

Run `go test ./...` for Go changes. The test suite uses fixtures. For catalog or search behavior changes, check the SQLite, embedded substring, and embedded word-prefix variants affected by the change. [Build and comparison commands](docs/embedded.en.md#compare-locally)

When behavior or examples change, update the corresponding English and Russian docs. Keep GeoNames attribution with redistributed catalogs and binaries that include them. [Data attribution](ATTRIBUTION.md)
