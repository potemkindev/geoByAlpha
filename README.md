# geo-by-alpha

**English** · [Русский](README.ru.md)

geo-by-alpha is a self-hosted HTTP API and a Go library for place-name autocomplete. It searches a local GeoNames `cities500` catalog and returns place IDs, Russian or English labels, coordinates, and time zones. Queries run locally without a GeoNames API key.

## Quick start

From the repository root, use Go 1.24 or newer and `curl`. Download the four GeoNames files into `data/source`. The two ZIP files are read directly. [GeoNames downloads](https://download.geonames.org/export/dump/)

```sh
(
  set -e
  mkdir -p bin data/source
  for file in cities500.zip alternateNamesV2.zip countryInfo.txt admin1CodesASCII.txt; do
    curl -fL --retry 3 -o "data/source/$file" "https://download.geonames.org/export/dump/$file"
  done
  go build -buildvcs=false -trimpath -o bin/geo-by-alpha ./cmd/geo-by-alpha
  ./bin/geo-by-alpha build --source-dir data/source --output data/geo.sqlite
)
```

Start the server.

```sh
./bin/geo-by-alpha serve --config config.example.toml
```

In another terminal, check readiness and search for Vladivostok using a Russian query with English result labels.

```sh
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS --get http://127.0.0.1:8080/v1/search \
  --data-urlencode 'q=владивосток' --data 'lang=en&country=RU&limit=1'
```

The SQLite server uses whole-name prefixes for two-character queries and substring matches from three characters. Two optional builds embed the data in the HTTP server binary. One keeps the same search behavior and the other matches from the start of any word. [Embedded builds](docs/embedded.en.md)

## HTTP API

| Request | Response |
| --- | --- |
| `GET /v1/search?q=vl&lang=en&country=RU&limit=10` | Ranked results in `results` |
| `GET /v1/places/2013348?lang=ru` | One place by GeoNames ID |
| `GET /v1/meta` | Dataset metadata, including source file SHA-256 hashes |
| `GET /healthz` | Readiness status |

See the [HTTP API and configuration reference](docs/api.md) for request parameters, response fields, search ranking, and TOML settings.

For an AI-assisted integration into an existing application, see the [agent integration guide](docs/agent-integration.md).

## Use from Go

The current module path is `geo-by-alpha`. To use it from an existing Go module, point a local replacement at the checkout. The command below assumes the two projects are sibling directories.

```sh
go mod edit -require=geo-by-alpha@v0.0.0
go mod edit "-replace=geo-by-alpha=$(cd ../geo-by-alpha && pwd)"
```

```go
package main

import (
    "context"
    "fmt"
    "log"
    "os"

    geoalpha "geo-by-alpha"
)

func main() {
    if len(os.Args) != 2 {
        log.Fatal("usage: go run main.go /path/to/geo.sqlite")
    }
    if err := search(os.Args[1]); err != nil {
        log.Fatal(err)
    }
}

func search(path string) error {
    ctx := context.Background()
    index, err := geoalpha.Open(ctx, path, geoalpha.DefaultOptions())
    if err != nil {
        return err
    }
    defer index.Close()

    places, err := index.Search(ctx, geoalpha.SearchRequest{
        Query: "владивосток", Language: "en", Country: "RU", Limit: 1,
    })
    if err != nil {
        return err
    }
    for _, place := range places {
        fmt.Printf("%d %s\n", place.GeonameID, place.Name)
    }
    return nil
}
```

Save the example as `main.go`, run `go mod tidy`, then run `go run main.go ../geo-by-alpha/data/geo.sqlite`. The index opens read-only. Use `Place(ctx, id, lang)` for a lookup by ID and `Metadata()` to identify the open snapshot.

## Update the dataset

Download a fresh set of source files and build a separate index.

```sh
./bin/geo-by-alpha build --source-dir data/source --output data/geo.next.sqlite
```

Stop the server, set `[index].path` to `data/geo.next.sqlite` in your TOML, and restart. Check `/healthz` and the hashes in `/v1/meta`. To roll back, restore the previous path and restart. A relative index path is resolved from the directory containing the TOML file.

## Contributing

Run `go test ./...` from the repository root. Tests use fixtures and run without the full GeoNames download or generated snapshots. When reporting a search issue, include the query parameters, expected and actual GeoNames IDs, the server variant, and the relevant `/v1/meta` fields. Update both language versions when changing documented behavior.

## Licenses

The code is available under the [MIT License](LICENSE). The GeoNames data is available under CC BY 4.0. Include the [data attribution](ATTRIBUTION.md) when redistributing an index or a binary that contains it.
