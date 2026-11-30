# 001 — ревью, цикл 1

Gates: зелёные (`gates-r1.log`) · Интеграционные: зелёные (`integration-r1.log`) · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` (написано до ревью Neon) · Neon: `neon-review-1.json` (`rework`)

## Замечания

| # | Автор | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | neon | major | executor_error | `extension_repo/table.go:128-145` | `pgErr.Detail` без проверки `pgErr != nil`: `IsForeignKeyViolation` смотрит на подстроку, `pgErr` заполняется побочно веткой `23514`. Нет unit-тестов пакета | **Принято, на доработку.** Lead это пропустил |
| N4 | neon | minor → **major** | executor_error | `cmd/scaffold/extension_integration_test.go:351-383` | Документ перепроводится с `brandId: null` до `PlanDeletion`, поэтому путь «помеченный проведённый документ через расширение → справочник» (`ownerColumn = id`, `h.posted`) не проверен | **Принято с повышением до major**: это новый код и явная часть критерия 6 («в том числе проведённый»), без теста критерий не доказан |
| N2 | neon | minor | executor_error | `frontend/tests/*` | Фронтенд-lint, unit и `form-draft.spec.ts` не прогнаны | **Принято, закрыто Lead**: прогон в `frontend-r1.log`; gates теперь запускают `npm run lint` и `npm run test:unit` при изменениях фронтенда |
| N3 | neon | minor | pre_existing | `reporting/compiler/discovery.go:120-128` | Дерево полей отчётов показывает поля расширений (с этого среза — и ссылки с дочерними полями), а их выбор даёт 403 | **Записано**, отдельной задачей вместе с «полями расширения в отчётах» |
| N5 | neon | nit | executor_error | `httpvalue/optional_id.go:16-33` | `ReadToken` до `PeekKind`, в отличие от соседних кодеков | Записано, без возврата |
| L1 | lead | minor | executor_error | `httpvalue/optional_id.go` | Нет `MarshalJSONTo` | Записано, без возврата |
| L2 | lead | nit | executor_error | `contracts/generator.go:241` | `z.guid()` вместо `z.uuid()` | Записано. Neon считает `z.guid()` согласованным, оставить |
| L3 | lead | nit | spec_gap | `docs/systems/configuration-layers.md` | Файловая карта без новых файлов | Записано, без возврата |
| L4 | lead | minor | spec_gap | `frontend/components/shared/auto-form.tsx:292` | `null` при очистке уходит и для ссылок объектов базы | Записано: поведение верное |

## Итог
На доработку: N1, N4. Записано без доработки: N2 (закрыто Lead), N3, N5, L1–L4. Статус: **rework**.
