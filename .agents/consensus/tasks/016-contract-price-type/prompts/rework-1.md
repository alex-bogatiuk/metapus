Доработка среза `.agents/consensus/tasks/016-contract-price-type/spec.md` после ревью, цикл 1. Принято одно замечание (major). Остальное Lead исправил сам — не трогай: `docs/sdk/CHANGELOG.md`, `docs/sdk/README.md`, doc-комментарии в `pkg/sdk/sdktest/router.go`, `contract_trade/model.go`, `contract_trade_repo/repo.go`, `pkg/sdk/catalogs/contract/contract.go` и текст ошибки в `ContractTrade.Validate`.

## N2 (major): тест гонки не доказывает удержание FOR SHARE

`configurations/trade/content/contract_price_type_integration_test.go`, подтест `TestContractPriceTypeLocksCurrency/currency_update_waits_for_contract_commit`.

Сейчас конкурирующий `PUT /catalog/price-types/:id` запускается после того, как `POST /catalog/contracts` целиком отработал в транзакции, то есть строка `cat_contracts__trade` уже вставлена. Её внешний ключ `REFERENCES cat_price_types(id)` берёт `FOR KEY SHARE`, а он сам конфликтует с `FOR UPDATE` из `price_type_repo.Lock`. Поэтому тест остаётся зелёным, даже если убрать `FOR SHARE` из `price_type_repo.Reader.Get`. Окно между проверкой валюты в `contract_trade.BeforeWrite` и вставкой строки расширения не проверено.

Что нужно:
1. Приостановить запись договора **после** `BeforeWrite` расширения и **до** вставки строки в `cat_contracts__trade`. Платформенный способ: `Configure` у регистрации справочника (`internal/infrastructure/http/v1/auto_registration.go:70`, в SDK — `registry.AutoCatalog`). Договор регистрирует платформа (`internal/platformcontent/catalogs.go:103`). Найди его регистрацию в реестре теста (`f.reg.Catalogs()`, приведение типа к `*registry.AutoCatalog[contract.Contract, *contract.Contract]` или как получится через SDK). Повесь через `Configure` хук `OnBeforeCreate`, который выполняется после хука записи расширения и до `repo.Create` (проверь порядок в `internal/domain/service.go`). Хук должен ждать сигнала теста только для договора этого подтеста. Если у хуков другой порядок или `Configure` недоступен из SDK, найди другую точку остановки в том же окне и объясни выбор в отчёте. В `internal/` ради теста не добавляй ничего.
2. Пока `POST` стоит в хуке, запусти `PUT` смены валюты. Дождись через `pg_stat_activity` / `pg_blocking_pids`, что PostgreSQL держит его в ожидании транзакции `POST`. Только после этого отпусти `POST`. В этот момент в `cat_contracts__trade` ещё нет строки — проверь и это.
3. После коммита `POST` должен получить 201, а `PUT` — 422 `TRADE_PRICE_TYPE_CURRENCY_LOCKED`.
4. **Проверь опытом:** временно убери `FOR SHARE` из `price_type_repo.Reader.Get` и убедись, что подтест падает. Верни `FOR SHARE`. В отчёте приведи команду и вывод падения.
5. Тест не должен виснуть: таймауты на ожидания, а хук отпускается и при провале теста (`t.Cleanup` или `defer`).

Прогони `go test -tags integration -run 'ContractPriceType' ./configurations/trade/content/...` (Postgres — `METAPUS_TEST_ADMIN_DSN`, как в прошлом цикле), `go vet -tags integration ./...`, `golangci-lint run ./configurations/...`.

Отчёт — в `.agents/consensus/tasks/016-contract-price-type/sol-r2.md`: что изменено, как выбрана точка остановки, вывод опыта без `FOR SHARE`.
