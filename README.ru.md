# geo-by-alpha

[English](README.md) · **Русский**

geo-by-alpha — HTTP API для самостоятельного размещения и Go-библиотека для автодополнения названий населённых пунктов. Проект ищет по локальному каталогу GeoNames `cities500` и возвращает идентификаторы, русские или английские названия, координаты и часовые пояса. Запросы выполняются локально и не требуют ключа GeoNames API.

## Быстрый старт

Из корня репозитория запустите команды ниже. Понадобятся Go 1.24 или новее и `curl`. Скачайте четыре файла GeoNames в `data/source`. Два ZIP-архива читаются напрямую. [Выгрузки GeoNames](https://download.geonames.org/export/dump/)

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

Запустите сервер.

```sh
./bin/geo-by-alpha serve --config config.example.toml
```

В другом терминале проверьте готовность сервера и найдите Владивосток русским запросом с английскими подписями в ответе.

```sh
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS --get http://127.0.0.1:8080/v1/search \
  --data-urlencode 'q=владивосток' --data 'lang=en&country=RU&limit=1'
```

Версия с SQLite ищет двухсимвольные запросы по началу полного названия, а с трёх символов — по подстроке. В двух дополнительных сборках данные включены в исполняемый файл HTTP-сервера. Одна сохраняет то же поведение, другая ищет по началу любого слова. [Сборки со встроенными данными](docs/embedded.md)

## HTTP API

| Запрос | Ответ |
| --- | --- |
| `GET /v1/search?q=vl&lang=en&country=RU&limit=10` | Отсортированные результаты в `results` |
| `GET /v1/places/2013348?lang=ru` | Населённый пункт по GeoNames ID |
| `GET /v1/meta` | Метаданные каталога, включая SHA-256 исходных файлов |
| `GET /healthz` | Статус готовности |

Параметры запросов, поля ответа, ранжирование и настройки TOML описаны в [справочнике HTTP API и конфигурации](docs/api.ru.md).

Для подключения к существующему приложению с помощью ИИ-агента используйте [инструкцию по интеграции](docs/agent-integration.ru.md).

## Использование из Go

Текущий путь Go-модуля — `geo-by-alpha`. Чтобы подключить его к существующему Go-модулю, укажите путь к локальной копии репозитория через `replace`. В примере оба проекта находятся в соседних каталогах.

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

Сохраните пример как `main.go`, выполните `go mod tidy`, затем `go run main.go ../geo-by-alpha/data/geo.sqlite`. Индекс открывается только для чтения. Для получения карточки по ID вызовите `Place(ctx, id, lang)`, для получения сведений об открытом снимке — `Metadata()`.

## Обновление каталога

Скачайте свежий комплект исходных файлов и соберите отдельный индекс.

```sh
./bin/geo-by-alpha build --source-dir data/source --output data/geo.next.sqlite
```

Остановите сервер, укажите `data/geo.next.sqlite` в `[index].path` в конфигурации TOML и запустите сервер снова. Проверьте `/healthz` и контрольные суммы в `/v1/meta`. Для отката верните прежний путь и перезапустите сервер. Относительный путь к индексу отсчитывается от каталога с TOML-файлом.

## Участие в разработке

Запустите `go test ./...` из корня репозитория. Тесты используют фикстуры и работают без полных выгрузок GeoNames и сгенерированных снимков. В сообщении об ошибке поиска укажите параметры запроса, ожидаемые и фактические GeoNames ID, вариант сервера и относящиеся к ошибке поля `/v1/meta`. При изменении описанного в документации поведения обновляйте обе языковые версии.

## Лицензии

Код доступен по [лицензии MIT](LICENSE). Данные GeoNames доступны по CC BY 4.0. При распространении индекса или бинарника со встроенными данными приложите [атрибуцию данных](ATTRIBUTION.md).
