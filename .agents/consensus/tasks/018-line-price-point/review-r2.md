# 018 — ревью, цикл 2

Gates: зелёные · Интеграционные: зелёные (`integration-r2.log`) · Покрытие: `coverage-r2.txt` (166 строк, 1 без покрытия — прежняя защитная паника `NewRouter`) · Diff: `diff-r2.patch` (дельта: `diff-r2-delta.patch`) · Ревью Lead: `review-r2-lead.md` · Neon: `neon-review-2.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1, 3 | `TestReplacementPointWrapsTheBase` | да |
| 2 | `TestReplacementPointRejectsMisuse`, `TestReplacementPointGetWaitsForAllWrappers`, `TestReplacementPointResolutionUsesSortedKeys`, `TestRegistryDoesNotExposePointResolution` | да |
| 4 | `TestStackResolvesReplacementPoints`, `TestNewRouterResolvesReplacementPoints` | да |
| 5 | `TestOrderLinesTakeThePriceList` (с `canceled_register_read_keeps_the_cause`) | да |
| 6, 7 | `TestFillPricesAsksThePricer` | да |
| 8 | `TestLineAmount` | да |
| 9 | `TestLinePricePointReplacedByAddOn` | да |
| 10 | тесты версий | да |

## Замечания

N1–N5 закрыты Sol, N6–N7 — Lead; оба архитектора подтвердили закрытие. Новых замечаний нет. Neon напомнил про `frontend/next-env.d.ts` — он в `consensus_excludes` и в коммит не входит.

## Итог
На доработку: — · Статус: approved (после согласия пользователя на коммит)
