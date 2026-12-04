# 004 — ревью Lead, цикл 1 (до чтения Neon)

Прочитано целиком: `settlement_parties/parties.go`, `settlement_parties_repo/parties.go`, `content/settlement_parties.go`, `content/register.go`, `content/configuration.go`, `content/seed.go`, модели и `basis.go` трёх документов, регистры, миграции `00002`, `00003`, `sdktest/configuration_integration.go`, `sdktest/postingtest`, тест `TestContractMustSuitTheDocument`. Проверено: хуки записи выполняются внутри транзакции (`runDocumentMutation`, `header_document_service.go:190`), поэтому `FOR SHARE` в хуках действует.

## Матрица критериев
Критерии 1–13 сопоставлены тестам в `sol-r1.md`; открыты тесты 5 (контракт и `Post` после пометки — проверяет 422, код, `posted = false`, неизменную версию), список подтестов 1–4, 10–12. Расхождений с критериями не найдено.

## Покрытие (`coverage-r1.txt`)
Непокрытые строки — ветки ошибок SQL, переполнения суммы и пустого `copyReference`; дефектов за ними не видно.

## Замечания
| # | Важность | Причина | Файл | Замечание |
|---|---|---|---|---|
| L1 | minor | executor_error | `pkg/sdk/sdktest/configuration_integration.go`, `pkg/sdk/sdktest/postingtest/` | Новые публичные символы SDK (`Assemble`, `WithSecurityProfile`, `MovementRefResolver`, пакет `postingtest`) без записи в `docs/sdk/CHANGELOG.md` |
| L2 | nit | executor_error | `configurations/trade/domain/settlement_parties/parties.go:OrganizationDimensions` | Возвращает `nil`, спецификация — пустую карту; поведение одинаково (цикл по nil-карте), критерий 10 зелёный |
| L3 | nit | executor_error | `configurations/trade/content/settlement_parties.go:configureSettlementHooks` | `BeforeCreate` разыменовывает `fields.organization` без проверки на nil; безопасно, пока хук ставится только трём документам, но обобщённая функция этого не гарантирует |
