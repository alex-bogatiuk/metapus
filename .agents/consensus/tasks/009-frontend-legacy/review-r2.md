# 009 — ревью, цикл 2

Gates: r2 зелёные после правки теста Lead (`gates-r2.log`; первый прогон — G1 ниже), r3 — после исправлений Lead по ревью (`gates-r3.log`) · Интеграционные: не требуются · Покрытие: `coverage-r2.txt` (7 изменённых строк Go, все покрыты) · Diff: `diff-r2.patch` (дельта: `diff-r2-delta.patch`) · Ревью Lead: `review-r2-lead.md` · Astra: `astra-review-2.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1, 4 | `TestEveryServedDocumentDeclaresCapabilities`, `TestEveryServedDatasetDeclaresAFieldTree`, `TestDatasetMetaAlwaysCarriesAFieldTree` | да |
| 2 | `tests/unit/document-capabilities.spec.ts` | да; обход правила записи в `postCurrentDocument` (N1) закрыт Lead |
| 3 | e2e `document-capabilities.spec.ts` | да; добавлены «проведение черновика только для чтения» (N1) и «копия, покинутая до ответа источника» (N2) |
| 5 | `TestReportProjectionRequiresSelectableFields`, `report-contracts`, `report-money` | да |
| 6 | `catalog-form-rules`, `integrations.spec.ts` | да |
| 7–9 | `sse-fetch`, `@ts-expect-error`, `TestBatchActionByFilterNegotiatesByAccept` | да |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| G1 | gates | minor | executor_error | `tests/document-capabilities.spec.ts:448` | e2e считал запросы точно; `next dev` (StrictMode) повторяет эффекты, Sol проверял production-сборкой | исправил Lead: сравнение по набору путей |
| N1 | astra | major | executor_error | `auto-form.tsx:640` | «Провести» у непроведённого черновика при `update: false, repost: true` шлёт тело формы в `PUT /repost` | принято, исправил Lead: ветка `/repost` только при `!formReadOnly`, иначе `POST /post` без тела. E2e «posting a read-only draft sends no form body»: красный без исправления, зелёный с ним |
| N2 | astra | minor | pre_existing | `auto-form.tsx:452` | вкладка копии, покинутая до ответа источника, при возврате пустая: кеш черновика есть, но не заполнен | принято, исправил Lead: кешированным считается только черновик с `serverSnapshot` (прочитанный). E2e «a copy left before its source arrives…»: красный без исправления, зелёный с ним |
| L1 | lead | nit | — | `movements/page.tsx`, `related/page.tsx` | до старта загрузки метаданных возможен кадр «недоступны» | записано |
| L2 | lead | nit | pre_existing | `auto-form.tsx` `postCurrentDocument` | при `update: true, repost: false` проведение не записывает несохранённые правки | записано, follow-up |
| L3 | lead | вопрос | — | `auto-form.tsx` `startRead` | `startRead` только для чтений с источником | Astra: принято; риск — N2 |

## Ответ Astra на отклонённые
N6 (цикл 1): Astra согласна — ключ Map в памяти вкладки, отдельная задача для HTTP-клиента.

## Итог
На доработку: — (N1, N2 исправил Lead) · Записано без доработки: L1, L2 · Статус: approved при зелёных gates r3
