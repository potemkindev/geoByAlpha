# Integrating geo-by-alpha into an application

**English** · [Русский](agent-integration.ru.md) · [Agent entry point](../AGENTS.md)

Use this guide to add or replace place autocomplete in an existing application. The HTTP API works with any language. The Go library is an option if a Go application needs to open a local SQLite index in-process. [Go example](../README.md#use-from-go)

## 1. Find the existing integration points

- Find the search request handler, how a suggestion is selected, and which fields are saved or sent downstream. Check which consumers expect the existing response format.
- Identify how the application gets the display language and any explicit country selection. Check how it handles empty results, timeouts, and a previous search provider, if present.
- Select the server by the required search behavior. SQLite and the embedded substring build use full-name prefix matching for two characters and substring matching from three. Choose the embedded word-prefix build when a query should match from the start of any word, such as `Пете` for Санкт-Петербург. Record the selected build in the integration configuration or deployment notes. [Server variants](embedded.en.md)

## 2. Connect and verify the service

- Use the application's configuration mechanism for the base URL and a finite client timeout. Keep the timeout within the application's request budget and allow for the service's configured query timeout and network overhead. For a web app, use its existing backend route to call the service. The standalone service accepts anonymous requests and sends no CORS headers.
- Resolve the base URL from the caller's environment. With separate containers, use the service name on the shared network and an address the service listens on inside its container. Use the actual deployment configuration for the port.
- Check `GET /healthz` for readiness. Record `schema_version` and source file hashes from `GET /v1/meta`. For embedded builds, also record `engine`, `format_version`, and `snapshot_id`.

The commands use `GEO_API_BASE_URL` as a shell variable for the example client. Set it to the address reachable from the environment running the commands.

```sh
geo_url="${GEO_API_BASE_URL:-http://127.0.0.1:8080}"
curl -fsS --max-time 2 "$geo_url/healthz"
curl -fsS --max-time 2 "$geo_url/v1/meta"
curl -fsS --max-time 2 --get "$geo_url/v1/search" \
  --data-urlencode 'q=владивосток' --data 'lang=en&country=RU&limit=1'
curl -fsS --max-time 2 "$geo_url/v1/places/2013348?lang=ru"
```

## 3. Wire search and selection

1. Build `GET /v1/search` with the HTTP client's query encoder. Pass the original query text and let the service normalize it. For autocomplete, wait until the input can form a valid query. The server requires at least two Unicode code points after normalization. Debounce input and cancel or ignore responses for superseded queries if the application does not already do so.
2. Set `lang=en` or `lang=ru` explicitly when the application has a display language. Pass `country` only for an explicit country filter, as an uppercase two-letter code. The country filter removes results from other countries. Country ranking is configured separately. Keep `limit` within the configured maximum or omit it to use the service default. [Parameters and defaults](api.md)
3. Map each item from `results` to the application's suggestion shape in the order received. Use `geoname_id` as the selection and persistence identifier, `name` as the display label, and optionally `matched_name` to explain a match. Keep IDs lossless through JSON decoding, state, and storage. Treat `region_code`, `region_name`, and `timezone` as nullable. If time zone is required downstream, handle the missing value explicitly.
4. To refresh a saved place or show its full details, call `GET /v1/places/{geoname_id}` with the intended display language. A `404` means the saved ID is absent from the queried catalog. Keep the existing saved value and handle the missing record in the application's flow.
5. Handle HTTP status before reading results. A `200` with an empty array is a successful search. Treat `400` as invalid input or a client mapping error. Treat `503`, network timeouts, and other server errors as a service failure. If the application has a fallback provider, retain its existing fallback rules or change them explicitly for this integration. [Error contract](api.md#errors)

## 4. Check the integration before enabling it

| Scenario | Expected result |
| --- | --- |
| Search `владивосток` with `lang=en&country=RU&limit=1` | On the full catalog, the suggestion contains ID `2013348` and displays `Vladivostok`. |
| Search `Пете` with `lang=ru&country=RU&limit=50` in word-prefix mode | The full catalog includes Санкт-Петербург, ID `498817`. |
| Select a result, save it, and reload with another language | The selected ID stays the same and the label can change. |
| Return an empty list, a missing region or time zone, or no `matched_name` | The application renders the response without substituting a bogus value. |
| Return an invalid request, an unknown ID, or a service timeout | The application selects the corresponding error or fallback path. |
| Return two search responses out of order | The suggestions reflect the latest query. |

Use fixtures for the client and a local instance for the real HTTP checks. For an existing application switching providers, verify that it can return to the previous configuration if the rollout needs to be reversed. Record the configured search mode, the changed call sites, the checks run, and any checks still pending.
