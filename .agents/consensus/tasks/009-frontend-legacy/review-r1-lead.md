# 009 — ревью Lead, цикл 1

Gates r1 зелёные: Go, контракты, typecheck, lint, 241 unit, e2e 41 passed (локально, порт 3199; в Docker Sol гонял production-сборку — gates подтвердили на dev-сборке). Покрытие Go: изменённых строк с операторами нет (тег JSON и комментарии).

## Матрица
- 1, 4 (стеки): `cmd/http-contracts/served_metadata_test.go` — реальные обработчики `/meta/entities`, `/meta/:name`, `/reports/:key/metadata` всех четырёх стеков; имена документов сверяются с `Documents()`+`CustomDocuments()`; `availableFields` — массив, не `null`. Доказывает.
- 2: `lib/document-capabilities.ts` — единый предикат `=== true`, массовые — флаг маршрута и операции. Применён в списке, форме, казначействе, «Помеченных объектах».
- 5: `useReportPage` без `null`; `[]` скрывает выбор полей; выбранные поля сбрасываются в `[]` при пустом дереве.
- 7: `sse-fetch` сравнивает media type без параметров, тело отменяется.
- 9: `TestBatchActionByFilterNegotiatesByAccept`.

## Замечания
- L1 (nit, scope): `auto-form.tsx` — запись проведённого документа и редактируемость теперь требуют `update` (раньше хватало `repost`). Документов с `repost` без `update` нет (`InferDocumentCapabilities`, явные регистрации крипто), поведение не меняется; правило логично (перепроведение принимает запрос изменения). Принять, вынести на оценку Astra.
- L2 (nit): «Изменить» в контекстном меню документа скрыт без `update`; открытие для чтения остаётся двойным щелчком/Enter. Согласуется с критерием 3.
- L3 (tooling): после e2e `next dev` переписывает `frontend/next-env.d.ts` (исключён из коммита); вернул вручную.

Blocker/major нет.
