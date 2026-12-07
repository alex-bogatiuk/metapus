# 016 — ревью, цикл 1

Gates: зелёные (`gates-r1.log`) · Интеграционные: зелёные · Покрытие: `coverage-r1.txt` · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Neon: `neon-review-1.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestTwoExtensionsOfOnePlatformCatalog` | да для справочника; путь документа не покрыт (N3) |
| 2 | `TestBeforeWrite/*`, `TestValidate` | да |
| 3 | `TestApplyContractPriceType/*` | да |
| 4–5, 7–9 | `TestContractPriceType*` | да |
| 6 | `TestContractPriceTypeLocksCurrency` | частично: подтест гонки не доказывает удержание `FOR SHARE` (N2) |
| 10–11 | gates, `route-extensions.spec.ts` | да |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1/L1 | neon, lead | major → minor | executor_error | `docs/sdk/CHANGELOG.md` | `sdktest.NewRouter` не записан в CHANGELOG и README | принято как minor: 5.2.0 не выпущена, правка документации; исправил Lead |
| N2 | neon | major | executor_error | `contract_price_type_integration_test.go:352` | PUT стартует после вставки `cat_contracts__trade`; `FOR KEY SHARE` внешнего ключа сам блокирует `FOR UPDATE`, тест зелёный и без `FOR SHARE` | принято → Sol r2 |
| N3/L2 | neon, lead | minor | spec_gap | `document_repo/extension.go:57` | два расширения шапки документа без теста | wontfix: две строки делегирования, симметричны справочнику |
| N4 | neon | minor | spec_gap | `pkg/sdk/sdktest/router.go` | тег, сборка `RouterConfig` в SDK, nil-репозиторий профилей | частично: комментарий дописал Lead; вынос хелпера в платформу и снятие тега — вне среза |
| N5/L4 | neon, lead | nit | spec_gap | `contract_trade/model.go:21` | текст 400 звучит как обязательность | исправил Lead |
| L3 | lead | nit | executor_error | `contract_trade/model.go` и др. | нет doc-комментариев | исправил Lead |

## Итог
На доработку: N2 · Исправлено Lead: N1, N4 (часть), N5, L3 · Записано без доработки: N3, N4 (вынос хелпера) · Статус: rework
