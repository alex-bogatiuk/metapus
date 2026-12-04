# 004 — ревью Lead, цикл 2 (до чтения Neon)

Прочитано: `diff-r2-delta.patch` целиком; `content/settlement_parties.go`, `settlement_parties/parties.go`, новые тесты `settlement_parties_test.go`, `TestSettlementPostingChecksOtherDocumentTypes`, изменения `pkg/sdk`, `sdk_boundary_test.go`, `CHANGELOG`/`README` SDK. Gates r2 зелёные.

## Закрытие замечаний цикла 1
| # | Закрыто? | Как проверено |
|---|---|---|
| N1 | да | `sdktest/configuration_integration.go` и `postingtest` удалены; добавлены только одноимённые обёртки/алиасы (`configuration.Assemble`, `postgres.NewRefResolverRepo`, `accumulation.Visitor`, `security.WithDataScope`, `security_profile.SecurityProfile/BuildSecurityContext`); CHANGELOG 3.14.0, `sdk.APIVersion`, `APIVersion()` trade и automotive = 3.14.0; хелпер профиля в тестах trade с `user != nil && user.IsAdmin` и тестом без пользователя |
| N2 | да | префиксное сравнение; опыт Sol с временным файлом в отчёте |
| N3 | да | `settlement_parties.Document` (`SettlementParties`, `SetOrganizationID`); `switch` удалён; ограничение типа в `configureSettlementHooks`; модуль проведения — утверждение типа; тест с собственным типом документа через `f.post` получает 422 |
| N4 | да | `ValidateOptionalReferences` первым; после `DefaultOrganization` — только `CheckContract`; модульные тесты: нулевой `Repo` (паника при обращении) и запись порядка чтений |
| N5 | да | ошибка валидации, тест в обоих пакетах |
| N6 | да | подтест «основная Z с большим кодом» |
| L2 | да | пустая карта, `TestOrganizationDimensions` |

## Покрытие (`coverage-r2.txt`)
Непокрытые строки — возвраты ошибок SQL и `GetByID`, переполнение суммы, пустой `copyReference`; дефектов не видно. `supplier_settlements/movement.go` — только объявления без тестируемых функций.

## Замечания
Нет.
