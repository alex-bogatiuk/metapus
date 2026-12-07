# 017 — отчёт Sol, раунд 1

## Сделано

- В `internal/infrastructure/storage/postgres/catalog_repo/lock.go` реализованы транзакционные блокировки по классу `0x4d485952` и OID таблицы. `hierarchy.go` использует тот же ключ. Установка локального `lock_timeout` общая с `command_repository.go`.
- В `auto_import.go` загрузка и `dryRun` берут исключительную блокировку до обработки строк. Занятый справочник даёт 409 `IMPORT_IN_PROGRESS` и запись WARN. Отмена запроса и SQLSTATE `55P03` или `57014` внутри цикла прерывают всю загрузку. Код и текст ответа определены в `internal/core/apperror/error.go`.
- Сервис и репозиторий валют получают блокировку до проверки уникальности и `ClearBase`. Ошибки БД при проверке ISO-кода передаются вызывающему коду, чтобы загрузка могла распознать таймаут.
- В `trade` разделены порты `price_type.Reader` и `Writer`. `BeforeSave` берёт исключительную блокировку перед строкой, `contract_trade.BeforeWrite` берёт разделяемую перед `Get`, а `Get` и `Main` читают с `FOR SHARE`. Удалены блокировки пары валют и связанная с ними предварительная проверка 409.
- Два режима блокировки доступны в фасаде `pkg/sdk/postgres/catalog_repo`. SDK и требование `trade.APIVersion()` подняты до 5.3.0, версия базы `trade` и требование `automotive.BaseVersion()` — до 4.0.0. Обновлены `docs/systems/{transactions,data-import}.md`, `docs/{trade,automotive}/README.md` и `docs/sdk/{README,CHANGELOG}.md`.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/infrastructure/storage/postgres/catalog_repo` · `TestLockCatalog` | Две сессии одновременно держат shared. Exclusive ждёт shared и exclusive, shared ждёт exclusive. Блокировки разных таблиц совместимы, повторные захваты в одной транзакции проходят при `lock_timeout=100ms`. `pg_locks` и `pg_blocking_pids` связывают ожидание с классом, OID таблицы и PID владельца в обоих направлениях `LockHierarchy` ↔ `LockCatalog`. После `ROLLBACK TO SAVEPOINT` остаётся взятый до точки сохранения и повторённый внутри ключ, ключ, впервые взятый внутри, освобождается. Проверены ошибки без транзакции, при REPEATABLE READ, для документа, пустой и отсутствующей таблицы. |
| 2 | `./internal/infrastructure/storage/postgres/catalog_repo` · `TestLockCatalogWithTimeout` | При чужом держателе вызов возвращает `ErrCatalogBusy` за 200 мс с допуском на выполнение теста. Предустановленные `100ms` сохраняют приоритет перед 10 с. После таймаута запрос в транзакции получает `25P02`. При успехе сохранены `0`, `2s` и более короткие `100ms`. |
| 3 | `./cmd/scaffold` · `TestImportsOfOneCatalogQueue/opposite_row_order` | При `matchByCode` триггер останавливает файл A→B перед блокировкой строки B после записи A. Файл B→A ждёт PID первого на `advisory` с OID таблицы. Оба ответа 200 с `applied: true`, в БД имена второго файла и два увеличения версии каждой строки. Overlay воспроизводит `40P01`. |
| 4 | `./cmd/scaffold` · `TestImportsOfOneCatalogQueue/{failed_row_keeps_lock,dry_run,busy,lock_timeout_A,statement_timeout_A}` | После ошибки SQL в первой строке и отдельно при `dryRun` вторая загрузка ждёт ключ первой. Версии подтверждают откат первой загрузки и запись второй. При удерживаемом тестом ключе и `lock_timeout=200ms` получены 409, точный код и текст. Число строк и счётчик попыток записи не изменились. SQLSTATE `55P03` и `57014` в середине файла откатывают первую запись и останавливают цикл до следующей. |
| 5 | `./configurations/trade/domain/catalogs/price_type` · `TestBeforeSave` и `./configurations/trade/domain/catalogs/contract_trade` · `TestBeforeWrite` | `LockWrites` первый для нового и существующего основного, неосновного, помеченного и при смене валюты. `ClearMain` вызывается только у допустимого основного. У договора с выбранным допустимым видом цен `LockReads` предшествует `Get`. При пустом поле вызовов нет. |
| 6 | `./configurations/trade/content` · `TestPriceTypeMainsSwapCurrencies` | Первый писатель остановлен после блокировки своей строки. Второй ждёт исключительную блокировку справочника у PID первого. Обе транзакции завершаются успешно, каждый основной вид оказывается в новой валюте. |
| 7 | `./configurations/trade/content` · `TestPriceTypeImportsQueue/{two_price_type_imports,form_before_price_type_import,price_type_import_before_form,contract_import_before_price_type_import,price_type_import_before_contract_import}` | В пяти сценариях второй запрос ждёт PID первого на `advisory` с OID `cat_price_types`. Файлы RUB→USD и USD→RUB применяются, остаётся один основной на валюту. PUT первым и загрузка следом дают два 200. Загрузка первой очищает прежний основной и повышает его версию, после чего PUT получает 409 `CONCURRENT_MODIFICATION`. Если загрузка договоров первая, обе её ссылки сохраняются, а обе строки смены валюты отклоняются с сообщением правила `TRADE_PRICE_TYPE_CURRENCY_LOCKED`. Если виды цен загружены первыми, обе новые валюты видны загрузке договоров и обе её строки отклоняются с сообщением правила `TRADE_PRICE_TYPE_CURRENCY_MISMATCH`. Точные коды проверяют `TestBeforeSave/used_currency_locked` и `TestBeforeWrite/currency_mismatch`. |
| 8 | `./configurations/trade/content` · `TestContractPriceTypeLocksCurrency/{currency_update_waits_for_contract_commit,deletion_mark_waits_for_contract_commit}` | POST договора остановлен после его хука перед INSERT шапки. PUT ждёт PID договора на `advisory` с OID `cat_price_types`, затем получает 422 `TRADE_PRICE_TYPE_CURRENCY_LOCKED`. Пометка удаления ждёт тот же PID на `transactionid` во время UPDATE строки, затем получает 200 и ставит пометку. В обоих случаях POST возвращает 201 и ссылка договора сохранена. |
| 9 | `./cmd/scaffold` · `TestCurrencyWritesLockTheCatalog` | PUT с `isBase` ждёт PID держателя `LockCatalog(currency)` на OID валют и после фиксации получает 200. Вторая пара запросов показывает такое же ожидание PUT за загрузкой валют. Оба запроса проходят, базовой остаётся RUB. |
| 10 | `./pkg/sdk` · `TestCompatible`, `./internal/architecture` · `TestSDKIsAFacade`, `./configurations/trade/content` · `TestTradeKeepsTheConfigurationContract`, `./configurations/automotive/content` · `TestAutomotiveKeepsTheConfigurationContract` | SDK 5.3.0 и публичный фасад, база 4.0.0 на SDK 5.3.0, сборка стека с `automotive.BaseVersion() == 4.0.0` и SDK надстройки 5.0.0. |
| 11 | `./configurations/trade/content` · `TestPriceType*`, `TestContractPriceType*`, `TestOrderLinesTakeThePriceList`. `./cmd/scaffold` · `TestDeclaredCatalogLoadsItemsFromAFile`, `TestGeneratedMigrationsRoundTripAndDocumentHooksRollback`, `TestDeclaredEntitiesServeCRUDAndPostingOverTheirGeneratedTables`. `./internal/infrastructure/storage/postgres/catalog_repo` · `TestHierarchyWritersSerializeMovesAndRejectExistingCycles` | Прошли прежние сценарии видов цен, договоров и заказов, XLSX/CSV и загрузки иерархического справочника, ограничений записи и отката хуков. Тест иерархии проверяет запись через сервис и репозиторий, отказ при существующем цикле и прежние ограничения перемещения. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — успешно. Go вывел предупреждение о записи stat cache за пределами песочницы, все команды вернули 0.
- `go test -short ./internal/architecture/...` — успешно.
- `go test -short ./configurations/... ./pkg/sdk/... ./internal/infrastructure/storage/postgres/catalog_repo/... ./internal/infrastructure/http/v1/... ./internal/domain/catalogs/currency/...` — успешно.
- `golangci-lint run ./...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — проверены все четыре конфигурации.
- `METAPUS_TEST_ADMIN_DSN=… go test -tags integration -p=1 -count=1 -v <строка из integration>` — все три строки прошли на PostgreSQL 17 по указанному DSN. Дополнительно прошли `TestGeneratedMigrationsRoundTripAndDocumentHooksRollback` и `TestDeclaredEntitiesServeCRUDAndPostingOverTheirGeneratedTables` из `./cmd/scaffold`.
- `make check-configurations` — Go-команды, TypeScript, сборки Next.js и HTTP-контракты для всех четырёх конфигураций прошли. Проверка запущена на изолированной копии, чтобы сохранить текущее состояние рабочего фронтенда.
- `git diff --check` — успешно.

### Опыты без механизма

Команды выполнялись с тем же `METAPUS_TEST_ADMIN_DSN`. Go overlay подменял ровно один файл на опыт. Копии исходников и JSON лежат в `/tmp/metapus-017-overlays/`.

**Критерий 3.** `no-import-lock.json` подменял `internal/infrastructure/http/v1/auto_import.go`. Из копии удалён захват `LockCatalogWithTimeout` из начала транзакции, а в разбор ошибки строки добавлена печать PostgreSQL SQLSTATE.

```bash
go test -overlay=/tmp/metapus-017-overlays/no-import-lock.json \
  -tags integration -p=1 -count=1 -v \
  -run '^TestImportsOfOneCatalogQueue$/^opposite_row_order$' ./cmd/scaffold
```

```text
expected: "advisory"
actual  : "transactionid"
overlay: PostgreSQL SQLSTATE 40P01: deadlock detected
map[applied:false created:0 dryRun:false errors:[map[column: line:3 message:строка не записана]] updated:1]
actual  : []string{"first A", "gate B"}
--- FAIL: TestImportsOfOneCatalogQueue/opposite_row_order
```

**Критерий 8.** `no-contract-read-lock.json` подменял `configurations/trade/domain/catalogs/contract_trade/model.go`. Из копии удалён вызов `LockReads` перед `Get`.

```bash
go test -overlay=/tmp/metapus-017-overlays/no-contract-read-lock.json \
  -tags integration -p=1 -count=1 -v \
  -run '^TestContractPriceTypeLocksCurrency$/^currency_update_waits_for_contract_commit$' \
  ./configurations/trade/content
```

```text
expected: "advisory"
actual  : "transactionid"
wait query: SELECT currency_id FROM cat_price_types WHERE id = $1 FOR UPDATE
expected: "ExclusiveLock"
actual  : ""
--- FAIL: TestContractPriceTypeLocksCurrency/currency_update_waits_for_contract_commit
```

Оба опыта завершились с кодом 1. Во втором после отпускания затвора PUT всё ещё возвращает 422, поэтому тест отличает ожидание блокировки справочника от ожидания блокировки строки.

## Отступления

- Начальный `main` указывал на `37d34ca9`, следующий коммит после `1eb970d7`. Он меняет только проверки и протокол consensus.
- В критерии 4 пакет `cmd/scaffold` снижает фактическое ожидание до 200 мс через PostgreSQL `lock_timeout` своего пула. Переменная `importLockTimeout` приватна для пакета HTTP, её значение в этом прогоне — 10 с.
- В критерии 7 существующий контракт `ImportRowError` передаёт `line`, `column` и `message`. Интеграционный тест сравнивает точные сообщения и строки, а тесты хуков проверяют коды бизнес-правил. Поле кода для ошибки строки потребовало бы изменения HTTP-контракта за пределами спецификации.
- По указанию сохранять журнал consensus использую этот отчёт для двух известных циклов вне среза. Первый — порядок `lockMarked` и записи помеченного договора с помеченным видом цен. Второй — `sys_sequences` и уникальный код при конкуренции явного кода из файла с автоматическим кодом из формы.

- Песочница открывает `.agents/` только на чтение. Отчёт сохранён как `sol-r1-017.md` в корне репозитория после отказа в записи по заданному пути.

## Вопросы к архитекторам

- Нет.
