# 011 — ревью, цикл 2 (сведение)

Gates r2 (после fix-gates-2): build, vet, vet-integ, arch, tests, lint, contracts, integration, typecheck, lint-fe — зелёные. `unit-fe` красный из-за чужой фронтенд-работы в том же рабочем дереве (`auth-scope`, `configuration-boundary`, `list-view-contracts`; задача 011 фронтенд не трогает). Первый прогон r2 был красным по `lint` (SA1019 `go/ast.Object` в `addon_registers_test.go`) — G1, исправлено Sol через `go/types`. Diff: `diff-r2.patch`, дельта `diff-r2-delta.patch` (файлы чужой работы исключены). Ревью Lead: `review-r2-lead.md`. Neon: `neon-review-2.json` — `approve`.

## Матрица критериев
Все 11 критериев доказаны (матрица — `neon-review-2.json` summary, совпадает с проверкой Lead). N1–N6 первого цикла закрыты по существу.

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| G1 | gates | minor | executor_error | `internal/architecture/addon_registers_test.go` | SA1019 `go/ast.Object` | исправлено (fix-gates-2) |
| N1 | neon | nit | spec_gap | `internal/infrastructure/http/v1/auto_movements_test.go:375` | `RegisterCustomDocument` не покрыт тестом владения FLS | записано без доработки: код покрыт тем же `rememberDocumentOwner`, отдельный тест — мелочь |
| L4 | lead | nit | executor_error | `auto_movements.go` | повторная `validateMovementSource` O(D×S) при построении метаданных | записано без доработки |
| L5 | lead, neon | nit | tooling_gap | `.agents/consensus/bin/gates` | unit-покрытие без `-coverpkg`: межпакетные тесты дают ложные «непокрытые» строки в `coverage-rN.txt` | записано; правка gates — отдельно |
| N1b | neon | nit | executor_error | `docs/automotive/architecture.md:262` | устаревшая фраза «вместе со справочником и движениями надстройки» | исправил Lead |

## Итог
На доработку: — · Записано без доработки: N1, L4, L5 · Статус: approved
