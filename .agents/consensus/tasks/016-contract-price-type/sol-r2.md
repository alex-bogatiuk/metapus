# 016 — Доработка после ревью, цикл 1

## Сделано

- **N2 (major)** — подтест `TestContractPriceTypeLocksCurrency/currency_update_waits_for_contract_commit` приостанавливает запись договора до вставки строки расширения. `pg_stat_activity` и `pg_blocking_pids` подтверждают, что `PUT` ждёт транзакцию `POST`. После коммита `POST` возвращает 201 и строка содержит выбранный вид цен. `PUT` возвращает 422 с `TRADE_PRICE_TYPE_CURRENCY_LOCKED`.
- Оба запроса ограничены общим таймаутом в 15 секунд. Каждая проверка ожидания имеет лимит в 5 секунд. При падении проверки `defer` освобождает advisory lock, отменяет запросы и дожидается их завершения.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./cmd/scaffold` · `TestTwoExtensionsOfOnePlatformCatalog` | Два расширения проходят сборку, создание пишет обе таблицы, фильтр и поиск по каждому полю находят нужного контрагента. |
| 2 | `./configurations/trade/domain/catalogs/contract_trade` · `TestBeforeWrite/*`, `TestValidate` | Проверены пустое поле, нулевой UUID, `sale`, `supply`, `other`, неизвестный и помеченный вид цен, сохранение прежнего помеченного значения, несовпадение валют и договор без валюты. Сохранённое значение читается только для помеченного вида цен. |
| 3 | `./configurations/trade/domain/documents/customer_order` · `TestApplyContractPriceType/*` | Создание берёт значение договора, пустой договор оставляет `nil`. При явном выборе, изменении заказа и без договора — 0 вызовов порта. Ошибка порта передаётся вызывающему коду. |
| 4 | `./configurations/trade/content` · `TestContractPriceTypeIsServedWithTheContract` | HTTP-запись и чтение ID и представления, пропуск, `null`, нулевой UUID, фильтры с договором без строки расширения, 422 для поставки и несовпадения валют с сохранением версии, запись с прежним помеченным видом цен. |
| 5 | `./configurations/trade/content` · `TestContractPriceTypeFillsANewOrder` | Оптовая цена для черновика, `postImmediately` и `other`; основной вид без значения договора; явный вид, смена договора, 422 для помеченного и иновалютного вида цен, отсутствие подстановки в `PostAndSave` черновика версии 1. |
| 6 | `./configurations/trade/content` · `TestContractPriceTypeLocksCurrency`, `/currency_update_waits_for_contract_commit` | Обычный и помеченный договор блокируют смену валюты с 422 и новым текстом. После очистки смена проходит. В гонке триггер проверяет отсутствие строки расширения внутри транзакции `POST`. PostgreSQL показывает, что `PUT ... FOR UPDATE` ждёт именно эту транзакцию. После снятия паузы договор коммитится с 201, а `PUT` получает 422. Удаление `FOR SHARE` ломает проверку ожидания. |
| 7 | `./configurations/trade/content` · `TestContractPriceTypeBlocksDeletion` | Реестр `NewRouter` показывает блокировку от поля `priceTypeId` договора. Один вызов удаляет помеченный договор, помеченный вид цен и строку расширения. |
| 8 | `./configurations/trade/content` · `TestContractPriceTypeFollowsFieldPolicy` | Скрыты ID и представление; `POST` с полем и фильтр получают 403; пропуск и `null` сохраняют скрытое значение; при разрешённом чтении и запрещённой записи смена получает 403. |
| 9 | `./configurations/trade/content` · `TestContractPriceTypeImport` | XLSX с видом цен загружается, ошибка строки поставки откатывает создание и изменение, повторная загрузка без колонки сохраняет вид цен. |
| 10 | `./internal/architecture` · `TestSDKIsAFacade`, `TestSDKConfigurationsUseOnlyThePublicAPI`; `./pkg/sdk` · `TestCompatible`; `./configurations/trade/content` · `TestTradeKeepsTheConfigurationContract`; `./configurations/automotive/content` · `TestAutomotiveKeepsTheConfigurationContract` | Границы и версии SDK и `trade`, совместимость и сборка стека `automotive`. |
| 11 | `frontend/tests/unit/route-extensions.spec.ts` · `trade adds the sales price type to the platform's contract routes` | Контракт `/catalog/contracts` принимает пропуск поля, `null` и UUID после слияния маршрутов. |

## Опыт без `FOR SHARE`

Go overlay подменил `price_type_repo/repo.go` временной копией, из которой удалён только `FOR SHARE` в `Reader.Get`. Команда выполнена с `METAPUS_TEST_ADMIN_DSN` тестового PostgreSQL.

```bash
go test -overlay /private/tmp/metapus-016-n2.zN98QI/overlay.json \
  -tags integration -count=1 -v \
  -run '^TestContractPriceTypeLocksCurrency$/^currency_update_waits_for_contract_commit$' \
  ./configurations/trade/content
```

Ключевые строки вывода, код завершения 1.

```text
=== RUN   TestContractPriceTypeLocksCurrency/currency_update_waits_for_contract_commit
        Error:      Should be true
        Messages:   currency PUT must wait for contract POST before the extension row is inserted
        Error:      Condition never satisfied
    --- FAIL: TestContractPriceTypeLocksCurrency/currency_update_waits_for_contract_commit (5.03s)
FAIL
```

С `FOR SHARE` на рабочем коде подтест прошёл. Полный набор `ContractPriceType` из ревью также прошёл без overlay.

## Проверки

- `go test -tags integration -run 'ContractPriceType' ./configurations/trade/content/...` — прошёл на PostgreSQL.
- `go vet -tags integration ./...` — прошёл.
- `golangci-lint run ./configurations/...` — 0 замечаний.
- `git diff --check` — прошёл.

## Отступления

- `AutoCatalog.Build` вызывает `Configure` перед `installExtensions`. Хук из `Configure` сработал бы до `BeforeWrite`. Точка остановки — тестовый триггер `BEFORE INSERT ON cat_contracts`, который действует только для договора `CONCURRENT` в одноразовой БД. К этому моменту `CatalogService.Create` выполнил хуки `BeforeCreate` и дошёл до `repo.Create`. Триггер проверяет отсутствие строки расширения из той же транзакции и затем ждёт advisory lock. До вставки `cat_contracts__trade` её внешний ключ ещё не запрашивал `FOR KEY SHARE`.

## Вопросы к архитекторам

- Нет.
