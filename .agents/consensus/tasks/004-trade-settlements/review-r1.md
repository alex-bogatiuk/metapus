# 004 — ревью, цикл 1

Gates: зелёные (`gates-r1.log`) · Интеграционные: зелёные (`integration-r1.log`) · Покрытие: `coverage-r1.txt` · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Neon: `neon-review-1.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestGoodsIssueOwesThePayer` | да |
| 2 | `TestGoodsReceiptOwesTheSupplier` | да |
| 3 | `TestSettlementsFollowRepostAndUnpost` | да |
| 4 | `TestDocumentsTakeTheDefaultOrganization` | да |
| 5 | `TestContractMustSuitTheDocument` | да |
| 6 | `TestValidateSettlementReferences` (3 пакета) | да |
| 7 | `TestEffectivePayerID` | да |
| 8 | `TestRegisterMovementsForSettlements` | да; вызов через `pkg/sdk/sdktest/postingtest` — см. N1 |
| 9 | `TestDocumentsFilledFromACustomerOrder` | да |
| 10 | `TestDocumentsAreScopedByOrganization` | да |
| 11 | `TestSettlementMovementsFollowFieldPolicy` | да |
| 12 | `TestSeedMakesADefaultOrganization` | частично: ветка `NOT EXISTS` сида не доказана (N6) |
| 13 | `TestTradeRunsWithoutAnAddOn`, `TestAnAutomotiveTenantHoldsItsBase/...` | да |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 (+L1) | lead, neon | blocker | executor_error | `pkg/sdk/sdktest/configuration_integration.go`, `pkg/sdk/sdktest/postingtest/` | Новые символы SDK с собственной логикой склейки, переименованием (`MovementRefResolver`), nil-паникой в `WithSecurityProfile`, без CHANGELOG и `sdk.APIVersion` | принято. Lead видел только отсутствие CHANGELOG (minor); Neon прав, что это нарушение правила «только алиасы и одноимённые тонкие обёртки» |
| N2 | neon | major | tooling_gap | `internal/architecture/sdk_boundary_test.go:142` | `TestSDKTestStaysInTests` не ловит подпакеты `sdktest/...` | принято |
| N3 (+L3) | lead, neon | major | spec_gap | `configurations/trade/content/settlement_parties.go:24-82` | Закрытый `switch` по трём типам: документы надстройки и будущие документы базы молча пропускают проверку при проведении; nil-паника в обобщённом хуке | принято. Lead отметил только nil (nit); открытый интерфейс в домене — правильная точка расширения |
| N4 | neon | minor | executor_error | `configurations/trade/content/settlement_parties.go:54-69` | Нулевые ссылки проверяются после запросов к БД; повторный `HasActiveOrganization` после `DefaultOrganization` | принято; `Repo.GetByID` сохраняется (обход `PostAndSave`) |
| N5 | neon | minor | executor_error | `goods_issue/model.go:161`, `goods_receipt/model.go:123` | Разыменование `*e.OrganizationID` без проверки в публичном `RegisterMovements` | принято |
| N6 | neon | minor | executor_error | `configurations/trade/content/seed_integration_test.go:52-65` | Нет случая «основная Z с большим кодом уже есть, B с меньшим — нет» | принято |
| L2 | lead | nit | executor_error | `settlement_parties/parties.go:OrganizationDimensions` | `nil` вместо пустой карты по spec | принято попутно |

## Ответ Neon на отклонённые
Отклонённых нет.

## Итог
На доработку: N1, N2, N3, N4, N5, N6, L2 · Записано без доработки: — · Статус: rework
