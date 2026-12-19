# Сборки со встроенными данными

[English](embedded.en.md) · **Русский** · [README проекта](../README.ru.md)

Сборка со встроенными данными включает каталог GeoNames в исполняемый файл Go. Для запуска нужен только исполняемый файл. У него те же [HTTP API и настройки](api.ru.md), что у SQLite-сервера. Для сборки сначала подготовьте каталог SQLite по инструкции [быстрого старта](../README.ru.md#быстрый-старт).

| Сервер | Адрес без TOML | Поиск |
| --- | --- | --- |
| `geo-by-alpha` | `127.0.0.1:8080` | По началу полного названия для двух символов, по подстроке от трёх |
| `geo-by-alpha-embedded` | `127.0.0.1:8081` | Те же совпадения, что у SQLite |
| `geo-by-alpha-embedded-prefix` | `127.0.0.1:8082` | По началу любого слова от двух символов |

## Сборка с поиском по подстроке

Из корня репозитория экспортируйте каталог и запустите сборку с тегом `geo_embedded_data`.

```sh
go run -buildvcs=false ./cmd/geo-snapshot \
  --sqlite data/geo.sqlite --output cmd/geo-by-alpha-embedded/catalog.snapshot
CGO_ENABLED=0 go build -buildvcs=false -trimpath -tags geo_embedded_data \
  -o bin/geo-by-alpha-embedded ./cmd/geo-by-alpha-embedded
./bin/geo-by-alpha-embedded serve
```

## Сборка с поиском по началу слова

Поиск работает с началом любого слова в основном или альтернативном названии. Границами слов считаются пробелы и дефисы. Например, `new yo` находит New York, а `Пете` находит Санкт-Петербург.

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

## Настройка и обновление

Обе сборки принимают `serve --config FILE` для настройки HTTP, поиска и ранжирования. При использовании примера конфигурации SQLite обе сборки возьмут его значение `http.listen`, равное `127.0.0.1:8080`. Для параллельного запуска переопределите адрес через `--listen`.

Команда `version` и запрос `GET /v1/meta` возвращают одни и те же метаданные снимка, включая `engine`, `format_version` и `snapshot_id`. Для поиска по подстроке это `go-embedded` и формат 1. Для поиска по началу слова — `go-embedded-word-prefix` и формат 2. `snapshot_id` рассчитывается как SHA-256 по отсортированным именам входных файлов и их SHA-256. У сборок на одном наборе входных файлов он одинаковый.

Чтобы обновить встроенный сервер, соберите новый каталог SQLite, экспортируйте из него нужный снимок и пересоберите исполняемый файл с тем же тегом. Перед переключением проверьте новую сборку командой `version`. Для отката сохраните предыдущий исполняемый файл.

## Локальное сравнение

На Linux с Python 3 соберите все три сервера из одного каталога SQLite. Затем выполните скрипты сравнения из корня репозитория.

```sh
python3 scripts/compare-engines.py
python3 scripts/compare-word-prefix.py
```

См. результаты предыдущих замеров [SQLite](verification.md), [SQLite и встроенного поиска по подстроке](embedded-comparison.md), а также [поиска по началу слова](word-prefix.md). Устройство снимков описано в документах [формат 1](embedded-plan.md) и [формат 2](word-prefix-plan.md).
