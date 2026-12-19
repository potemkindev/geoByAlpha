# HTTP API and configuration

**English** · [Русский](api.ru.md) · [Project README](../README.md)

All endpoints use `GET` and return UTF-8 JSON. The examples use the SQLite server at `http://127.0.0.1:8080`. The [embedded builds](embedded.en.md) expose the same endpoints.

## Search

`GET /v1/search`

| Parameter | Meaning |
| --- | --- |
| `q` | Required search text. The normalized query must contain 2–80 Unicode code points with the default configuration. |
| `lang` | Optional label language, `en` or `ru`. By default, an initial Cyrillic letter selects Russian, and other queries select English. The first letter is used even if the query starts with digits or punctuation. |
| `country` | Optional filter for one country, using its two-letter uppercase GeoNames country code, such as `RU` or `US`. |
| `limit` | Optional positive integer. The default is 10 and the maximum is 50. |

```sh
curl -fsS --get http://127.0.0.1:8080/v1/search \
  --data-urlencode 'q=владивосток' --data 'lang=en&country=RU&limit=1'
```

Example response. Values can change between GeoNames snapshots.

```json
{
  "results": [
    {
      "geoname_id": 2013348,
      "name": "Vladivostok",
      "matched_name": "Владивосток",
      "country_code": "RU",
      "country_name": "Russia",
      "region_code": "RU.59",
      "region_name": "Primorskiy (Maritime) Kray",
      "latitude": 43.10562,
      "longitude": 131.87353,
      "timezone": "Asia/Vladivostok",
      "population": 604901,
      "feature_code": "PPLA"
    }
  ]
}
```

- `name`, `country_name`, and `region_name` use the requested language when available and fall back to the catalog label. `matched_name` is the indexed spelling that matched the query. It can use a different language from `name`.
- `latitude` and `longitude` are WGS 84 coordinates in decimal degrees. `timezone` is an IANA time zone ID. `region_code` is the GeoNames first-level administrative code, and `feature_code` is the GeoNames feature code.
- Unknown region codes, region names, and time zones are represented by JSON `null`.
- A valid search with no matches returns HTTP 200 and `{"results":[]}`.

### Matching and ranking

The catalog uses the worldwide GeoNames `cities500` extract, which includes places with more than 500 residents and administrative seats down to level four. The importer keeps populated-place records and excludes feature codes `PPLX`, `PPLH`, `PPLQ`, and `PPLW`. [GeoNames extract documentation](https://download.geonames.org/export/dump/readme.txt)

The search index includes primary GeoNames names, ASCII spellings, and active Russian and English alternatives. Search folds case, normalizes Unicode and whitespace, and treats `ё` as `е`. The original spelling is kept for display. The response language only affects labels, so a Russian query can return English names.

The SQLite and embedded substring builds match two-character queries from the start of the full name and allow a match anywhere in the name from three characters. The embedded word-prefix build matches from the start of any word, with spaces and hyphens as boundaries. For example, `yor` and `new yo` can both find New York in word-prefix mode.

Each GeoNames ID appears once. Results are ordered by country group (configured home country, configured priority country list, then the rest of the world), population descending, match quality, and GeoNames ID ascending. For match quality, an exact name ranks before a full-name prefix, followed by the other matches allowed by the selected build.

## Look up a place by ID

`GET /v1/places/{geoname_id}?lang=ru`

The ID must be a positive integer. The optional language defaults to `en`. The response is a single place object with the fields shown above. The search-only `matched_name` field is omitted. An ID outside the indexed catalog returns HTTP 404.

## Metadata and readiness

- `GET /v1/meta` returns the catalog `schema_version`, UTC build time `built_at`, source and license names and URLs, place and search-name counts, excluded feature counts, and a `sources` map of filenames to SHA-256 hashes. Embedded builds add `engine`, `format_version`, and `snapshot_id`.
- `GET /healthz` returns HTTP 200 with `{"status":"ok"}` when the index is ready, and HTTP 503 with `{"code":"unavailable"}` otherwise.

## Errors

| HTTP status | JSON `code` | Meaning |
| --- | --- | --- |
| 400 | `invalid_request` | Missing or invalid search text, unsupported language, malformed country code, invalid limit, or invalid GeoNames ID. |
| 404 | `not_found` | Unknown path or GeoNames ID absent from this catalog. |
| 405 | `method_not_allowed` | Request method other than GET. The response includes `Allow: GET`. |
| 503 | `unavailable` | Request canceled, query deadline exceeded, or index not ready. |
| 500 | `internal_error` | Unexpected server error. |

## Configuration

Pass a TOML file to `serve --config FILE`. Missing settings use defaults and unknown keys cause an error. [Example TOML](../config.example.toml)

| Setting | Default | Meaning |
| --- | --- | --- |
| `http.listen` | `127.0.0.1:8080` | HTTP bind address for SQLite. Embedded defaults with no TOML are `127.0.0.1:8081` and `127.0.0.1:8082`. |
| `http.query_timeout` | `200ms` | Positive request timeout in Go duration format. |
| `index.path` | `data/geo.sqlite` | SQLite file, relative to the TOML directory or to the working directory when no TOML is passed. Embedded builds read the snapshot from the executable. |
| `search.default_limit` | `10` | Positive result limit used when a request omits `limit`. |
| `search.max_limit` | `50` | Largest accepted limit, at least `search.default_limit`. |
| `search.max_query_chars` | `80` | Maximum length after normalization, in Unicode code points. Must be at least 2. |
| `ranking.home_country` | `"RU"` | First country group, as a two-letter uppercase code. |
| `ranking.cis_country_codes` | `["AM", "AZ", "BY", "KZ", "KG", "MD", "TJ", "TM", "UZ"]` | Priority country group after the home country. Set to `[]` to skip this group. |

The HTTP service accepts anonymous requests. For public access, keep it bound to loopback and use a reverse proxy for HTTPS, request rate limits, and concurrency limits. Route readiness checks to `/healthz`.
