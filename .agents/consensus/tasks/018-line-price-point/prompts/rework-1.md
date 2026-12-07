Доработка среза `.agents/consensus/tasks/018-line-price-point/spec.md` после ревью, цикл 1. Принято одно major и четыре minor. Lead уже исправил сам — не трогай: комментарий `BaseVersion` в `configurations/automotive/content/configuration.go`, `docs/automotive/README.md`, абзац контракта точки в `docs/systems/configuration-layers.md` (строка про ошибки) и строку 98 спецификации.

## N1 (major): `RegisterPrices` теряет причину ошибки регистра

`configurations/trade/domain/pricing/pricing.go:78-81`. Сейчас `logger.Warn` + `apperror.NewInternal(nil)`: теряются `context.Canceled`/`DeadlineExceeded` и SQLSTATE, а `middleware.ErrorHandler` при `Err == nil` не пишет `logger.Error`, и сбой БД уходит в журнал только как WARN.

1. Верни `apperror.NewInternal(fmt.Errorf("line_prices: read item price register: %w", err))`, без отдельного лога; убери импорт `pkg/sdk/logger`, если он больше не нужен.
2. Поправь doc-комментарий `LinePricer`: вместо «Log details with logger.Warn» — реализация возвращает общую внутреннюю ошибку и оборачивает причину (`%w`), не кладя цены, наценки и формулы в текст; журнал пишет платформа.
3. Тест: `RegisterPrices.LinePrices` с отменённым контекстом (вид цен задан, строка без цены) возвращает ошибку с `errors.Is(err, context.Canceled)` и кодом `apperror.CodeInternal`. Подтест в `TestOrderLinesTakeThePriceList` или рядом, где есть тенант.

## N2 (minor): `ResolvePoints` не должен попасть в SDK

`(*FactoryRegistry).ResolvePoints()` через алиас `registry.Registry = v1.FactoryRegistry` стал публичным методом SDK 5.4.0: база могла бы закрыть реестр в своём `Register` до `ReplacePoint` надстройки. Сделай пакетную функцию `v1.ResolvePoints(reg *FactoryRegistry)` (как `RegisterInLayer`, `AddOnHTTPContracts`), обнови вызовы (`configuration.Compose`, `OwnHTTPContractBundles`, `NewRouter`, тесты). В `pkg/sdk` её не выставляй. Если `docs/sdk/CHANGELOG.md` или `docs/systems/configuration-layers.md` упоминают метод — поправь.

## N3 (minor): детерминированное разрешение

В `ResolvePoints`:
- обходи точки в порядке отсортированных ключей;
- регистрацию закрывай до вызова обёрток (как сейчас — чтобы обёртка не могла объявить или заменить точку), но признак «разрешено» и `resolved` у точек ставь только после того, как все обёртки отработали без паники: во время разрешения `Get()` любой точки паникует одинаково при любом порядке;
- повторный вызов после успешного разрешения — ничего не делает; повторный вызов после паники в обёртке — явная паника (с ключом той точки, где упало, или с общим текстом про незавершённое разрешение), а не молчаливый возврат.
Тесты в `points_test.go`: две точки, обёртка одной вызывает `Get()` другой — паника; после паники обёртки повторный `ResolvePoints` паникует; сообщение при двух неисправных обёртках одинаковое при многократном запуске (первый ключ по сортировке).

## N4 (minor): дубль `LineID` в `FillPrices`

`configurations/trade/domain/documents/customer_order/state.go:127-135`: при вызове из Go две строки с одним ненулевым `LineID` перезаписывают друг друга в `byID`. Перед заполнением проверь уникальность и верни `apperror.NewInternal(fmt.Errorf("line_prices: duplicate line %s", lineID))` до вызова порта; подтест в `TestFillPricesAsksThePricer` (порт не вызван, строки не изменены).

## N5 (minor): пробелы тестов

1. `TestFillPricesAsksThePricer`, ошибочные подтесты: добавь вторую строку без цены и верни для неё корректную цену вместе с ошибочной записью — после ошибки обе строки не изменены (доказывает, что ответ применяется только после проверки всех строк, порядок записей в ответе не должен влиять).
2. `points_test.go`: нулевой дескриптор `&Point[fmt.Stringer]{}` в `DeclarePoint` и `ReplacePoint` — паника «use NewPoint».
3. Тест, что `v1.NewRouter` разрешает точки реестра, собранного без `configuration.Compose` (после `NewRouter` `Get()` возвращает реализацию). Возьми минимальный `RouterConfig`, как в существующих тестах роутера пакета `v1`.
4. `TestStackResolvesReplacementPoints`: путь старта сервера — `configuration.Compose(configuration.WithRegister(configuration.MustAssemble(shop), <register>))`, как в `internal/bootstrap/server/server.go` и в соседних тестах `stack_test.go`; и `OwnHTTPContractBundles(base)` без надстройки разрешает точку базы.

## Проверки

`go build ./... && go vet ./... && go vet -tags integration ./...`, `go test -short ./internal/architecture/...`, `go test -short -race ./internal/infrastructure/http/v1/ ./internal/configuration/ ./configurations/trade/... ./configurations/automotive/... ./pkg/sdk/...`, `golangci-lint run` по затронутым пакетам, `go run ./cmd/http-contracts -check`, интеграционные из `.agents/consensus/tasks/018-line-price-point/integration` (Postgres — `METAPUS_TEST_ADMIN_DSN`, как в прошлом цикле).

Отчёт — в `.agents/consensus/tasks/018-line-price-point/sol-r2.md`: что изменено по каждому N, тесты, проверки.
