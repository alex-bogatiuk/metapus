## Сделано

Реализовал срез 017. Полный отчёт с матрицей, командами и выводом overlay сохранён в [sol-r1-017.md](/Users/alexandrbogatiuk/GolandProjects/metapus/sol-r1-017.md). Песочница отклонила запись по заданному пути в `.agents/consensus/`.

- `catalog_repo/lock.go` и `hierarchy.go` используют общий транзакционный ключ по OID таблицы. Импорт берёт блокировку до обработки строк, включая `dryRun`, и возвращает 409 `IMPORT_IN_PROGRESS` при истечении ожидания.
- Запись валют и видов цен берёт исключительную блокировку. Договор с видом цен берёт разделяемую перед `Get`. Порты `price_type.Reader` и `Writer` разделены.
- SDK обновлён до 5.3.0, `trade` и требование `automotive.BaseVersion()` — до 4.0.0. Обновлена документация SDK, импорта, транзакций и конфигураций.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `catalog_repo` · `TestLockCatalog` | Режимы, повторный вход, разные таблицы, откат к savepoint, проверки контекста и общий ключ с иерархией. |
| 2 | `catalog_repo` · `TestLockCatalogWithTimeout` | `ErrCatalogBusy` при истечении ожидания, приоритет более короткого `lock_timeout`, восстановление настройки после успеха. |
| 3 | `./cmd/scaffold` · `TestImportsOfOneCatalogQueue/opposite_row_order` | Второй файл ждёт на OID справочника. Оба применяются, в базе значения второго. Overlay воспроизвёл `40P01`. |
| 4 | `./cmd/scaffold` · `TestImportsOfOneCatalogQueue` | Ошибка первой строки и `dryRun` сохраняют блокировку до конца загрузки. Занятый справочник даёт 409 до записи. `55P03` и `57014` внутри файла прерывают цикл и откатывают запись. |
| 5 | `price_type` · `TestBeforeSave`, `contract_trade` · `TestBeforeWrite` | `LockWrites` первый у основного, неосновного, помеченного и при смене валюты. У договора `LockReads` перед `Get`, при пустом поле вызовов нет. |
| 6 | `./configurations/trade/content` · `TestPriceTypeMainsSwapCurrencies` | Второй писатель ждёт ключ первого. Оба основных вида переходят в новые валюты. |
| 7 | `./configurations/trade/content` · `TestPriceTypeImportsQueue` | Два импорта видов цен, обе очередности с PUT и обе с импортом договоров. Проверены итоговые данные, конфликт версии и сообщения бизнес-правил. |
| 8 | `./configurations/trade/content` · `TestContractPriceTypeLocksCurrency` | Смена валюты ждёт ключ справочника и получает 422. Пометка ждёт строку и получает 200. Без `LockReads` overlay фиксирует ожидание `transactionid` вместо `advisory`. |
| 9 | `./cmd/scaffold` · `TestCurrencyWritesLockTheCatalog` | PUT ждёт ключ валют, удерживаемый тестом и затем импортом. Записи проходят, базовая валюта одна. |
| 10 | `./pkg/sdk` · `TestCompatible`, `./internal/architecture` · `TestSDKIsAFacade`, `trade/content` и `automotive/content` · тесты контрактов конфигураций | Версии, границы фасада и совместимость стека подтверждены. |
| 11 | `trade/content` · `TestPriceType*`, `TestContractPriceType*`, `TestOrderLinesTakeThePriceList`, прежние тесты `cmd/scaffold` и `catalog_repo` | Регрессии видов цен, договоров, заказов, загрузки и иерархии прошли. |

## Проверки

- `go build ./...`, оба `go vet`, короткие тесты и `golangci-lint run ./...` — успешно, линтер вернул 0 замечаний.
- `go run ./cmd/http-contracts -check` и `make check-configurations` — все четыре конфигурации прошли. Сборка конфигураций выполнена на изолированной копии.
- Все команды из файла `integration` прошли на PostgreSQL 17. Оба overlay дали ожидаемые падения.

## Отступления

- Начальный `main` был на `37d34ca9`, сразу после `1eb970d7`. Дополнительный коммит меняет только проверки и протокол consensus.
- В критерии 4 тест задаёт `lock_timeout=200ms` на соединениях тестового пула. Приватная переменная `importLockTimeout` в этом прогоне сохраняет значение 10 с.
- В критерии 7 HTTP-тест сравнивает точные сообщения ошибок строк. Существующий контракт строки содержит `line`, `column` и `message`, а коды бизнес-правил проверены тестами хуков.
- Два известных цикла вне среза записаны в отчёте. Запись самого отчёта по указанному пути требует доступа на запись в `.agents/`.

## Вопросы к архитекторам

- Нет.