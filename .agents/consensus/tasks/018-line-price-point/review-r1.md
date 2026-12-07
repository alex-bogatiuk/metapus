# 018 — ревью, цикл 1

Gates: зелёные · Интеграционные: зелёные (`integration-r1.log`) · Покрытие: `coverage-r1.txt` (154 строки, 6 без покрытия) · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Neon: `neon-review-1.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1, 3 | `TestReplacementPointWrapsTheBase` | да |
| 2 | `TestReplacementPointRejectsMisuse` | да; нулевой `&Point{}` не покрыт (N5) |
| 4 | `TestStackResolvesReplacementPoints` | частично: нет пути `Server.Register`, `OwnHTTPContractBundles(base)` и `NewRouter` без `Compose` (N5) |
| 5 | `TestOrderLinesTakeThePriceList` | да; ветка ошибки регистра не покрыта (N1) |
| 6 | `TestFillPricesAsksThePricer` | да |
| 7 | `TestFillPricesAsksThePricer` подтесты | частично: ответ из одной строки не доказывает применение после проверки всех строк (N5) |
| 8 | `TestLineAmount` | да |
| 9 | `TestLinePricePointReplacedByAddOn` | да |
| 10 | тесты версий | да |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 (L1) | lead, neon | major | executor_error | `configurations/trade/domain/pricing/pricing.go:78-81` | `NewInternal(nil)` теряет причину: `context.Canceled`, SQLSTATE; `ErrorHandler` при `Err == nil` не пишет `logger.Error` (проверил `middleware/error.go:35`), сбой БД уходит в WARN; не покрыто | принято, major (Lead поставил minor, довод Neon про уровень журнала верен) → Sol. Спецификация (строка 98) поправлена: формулировка «подробности в журнал через `logger.Warn`» подтолкнула к ошибке — частично `spec_gap` |
| N2 | neon | minor | spec_gap | `internal/infrastructure/http/v1/points.go:108` | метод `ResolvePoints` через алиас `registry.Registry` попал в SDK: база может закрыть реестр до надстройки | принято → Sol: пакетная функция `v1.ResolvePoints(reg)`, в SDK не выставлять |
| N3 | neon | minor | spec_gap | `points.go:108-116` | обход `map` в случайном порядке; `pointsClosed` до цикла — после паники повтор молча проходит | принято → Sol |
| N4 | neon | minor | spec_gap | `customer_order/state.go:127-135` | дубль `LineID` при вызове из Go перезаписывает строку в `byID` | принято → Sol |
| N5 | neon | minor | spec_gap | тесты | атомарность применения ответа, `NewRouter` без `Compose`, путь `Server.Register`, `OwnHTTPContractBundles(base)`, нулевой дескриптор | принято → Sol |
| N6 | neon | nit | executor_error | `configurations/automotive/content/configuration.go:45` | комментарий «4.0» | исправил Lead |
| N7 | neon | nit | spec_gap | `docs/automotive/README.md:17,19`, `configuration-layers.md:173` | устарели строки README; контракт ошибок звучал как фильтр платформы | исправил Lead |

## Итог
На доработку: N1–N5 · Исправил Lead: N6, N7, строка 98 spec · Статус: rework
