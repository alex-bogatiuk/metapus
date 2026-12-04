# 004 — ревью, цикл 2

Gates: зелёные (`gates-r2.log`) · Интеграционные: зелёные (`integration-r2.log`) · Покрытие: `coverage-r2.txt` · Diff: `diff-r2.patch` (дельта: `diff-r2-delta.patch`) · Ревью Lead: `review-r2-lead.md` · Neon: `neon-review-2.json` (approve)

## Матрица критериев
Критерии 1–13 доказаны (Neon и Lead); замечание цикла 1 по критерию 12 (N6) закрыто.

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | neon | minor | spec_gap | `settlement_parties/parties.go:50` | `Document` смешивает чтение для проверки и `SetOrganizationID`; документ без подстановки основной вынужден реализовывать мёртвый метод | принято, исправлено Lead: `Document` = `SettlementParties()`, `DefaultOrganizationDocument` = `Document` + `SetOrganizationID`; хук требует второй; тестовый документ надстройки реализует только первый; описано в `docs/trade/README.md`. Экспорт `ConfigureSettlementHooks` — когда у надстройки появится расчётный документ |
| N2 | neon | minor | executor_error | `settlement_parties/parties.go:130` | `CheckContract` не отклоняет нулевой договор сам; в `BeforeCreate` получает снимок до подстановки организации | принято, исправлено Lead: `ValidateOptionalReferences` в `CheckContract`, в `BeforeCreate` передаётся `doc.SettlementParties()` после `SetOrganizationID`; тест `TestCheckContractRejectsZeroContractWithoutReading` |
| N3 | neon | nit | spec_gap | `configurations/automotive/content/configuration.go:46` | `BaseVersion()` 1.0.0, а тесты надстройки используют символы `trade` 1.1.0 | записано без доработки: в монорепозитории корректно; решить при выносе `automotive` в свой репозиторий |

Проверка после правок Lead: `go build ./...`, `go vet` (с `integration`), `go test -short` trade/automotive/architecture, интеграционные trade и automotive, `golangci-lint ./configurations/trade/...` — зелёные.

## Итог
На доработку: — · Исправлено Lead: N1, N2 · Записано без доработки: N3 · Статус: approved
