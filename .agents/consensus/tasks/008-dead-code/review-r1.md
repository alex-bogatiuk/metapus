# 008 — ревью, цикл 1

Gates: зелёные после исправления инструментов (`gates-r1.log`) · Интеграционные: 46 PASS (19 тестов верхнего уровня), FAIL/SKIP нет · Покрытие: `coverage-r1.txt` · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Astra: `astra-review-1.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1–11 | как в `sol-r1.md` | да (Astra и Lead сверили тесты) |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| G1 | gates | major | tooling_gap | `bin/gates` | не было базы `METAPUS_TEST_DATABASE_DSN` | исправил Lead до ревью: `cmd/integration-test` с аргументами `go test` |
| N1 | astra | major | tooling_gap | `bin/gates:83` | очистка удаляла все базы с префиксом, в том числе чужие и оставленные для разбора | принято, исправил Lead: раннер печатает обе свои базы, gates удаляют только их и только после зелёной строки |
| N2 | astra | minor | pre_existing | `sdk/go/metapus/types.go:73` | в `Payment` Go и TS SDK нет `feeAmount`, `netAmount` | принято → доработка |
| N3 | astra | minor | spec_gap | `dto/export.go:10` | `filter` — `json.RawMessage`, контракт фронта принимает `scale` | принято → доработка: типизированный `[]filter.Item` |
| N4 | astra | nit | executor_error | `frontend/types/report-meta.ts:4` | комментарий ссылается на удалённый `platform.ReportMeta` | принято → доработка |
| L1 | lead | nit | executor_error | `sdk/typescript/src/index.ts:27` | `eventKind: string` вместо объединения литералов OpenAPI | принято → доработка |

## Итог
На доработку: N2, N3, N4, L1 · Исправлено Lead: G1, N1 · Статус: rework
