# 009 — ревью, цикл 1

Gates: зелёные · Интеграционные: не требуются · Покрытие: `coverage-r1.txt` (изменённых Go-строк с операторами нет; ветки TypeScript не измеряются) · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Astra: `astra-review-1.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `cmd/http-contracts` · `TestEveryServedDocumentDeclaresCapabilities` | да |
| 2 | `tests/unit/document-capabilities.spec.ts` | предикат — да; применение — частично: копия по прямому URL, страницы движений и связанных документов (N2, N3) |
| 3 | e2e `document-capabilities.spec.ts` | частично: смешанные `update`/`repost` (N4), обновление открытого списка без перезагрузки (N8), «Помеченные объекты» до сводки (N9) |
| 4 | `TestDatasetMetaAlwaysCarriesAFieldTree`, `TestEveryServedDatasetDeclaresAFieldTree` | да |
| 5 | `report-contracts.spec.ts`, `report-money.spec.ts` | контракт — да; формирование при `[]` проверено только заглушкой, компилятор падает на пустом SELECT (N1) |
| 6 | `catalog-form-rules.spec.ts`, `integrations.spec.ts` | частично: скрытая ошибка дня сброса (N5), черновик без секрета не проверен (N7) |
| 7 | `sse-fetch.spec.ts` + e2e | да |
| 8 | `@ts-expect-error` в tsc | да |
| 9 | `TestBatchActionByFilterNegotiatesByAccept` | да |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | astra | major | spec_gap | `compiler/compiler.go:288` | датасет из одних `FilterOnly` без `select`: пустой SELECT, `ToSql` — внутренняя ошибка; e2e проходит на заглушке | принято с другим исправлением: отчёт без колонок не формируется — ошибка валидации `apperror` вместо внутренней; spec (критерий 5) уточнён |
| N2 | astra | minor (было major) | executor_error | `auto-form.tsx:443` | `/new?copyFrom=` читает источник и даёт записать копию при `copy: false` (автодокументы: `create: true`, `copy: false`) | принято; понижено: копия на фронте — чтение и `create`, оба разрешены сервером, привилегий не прибавляет — это расхождение показа со списком |
| N3 | astra | major | pre_existing | `documents/[routePrefix]/[id]/movements/page.tsx:29` | страницы движений и связанных документов запрашивают данные без capability и до метаданных — по множественному префиксу из URL | принято: тот же класс «нет данных — можно», что убирает срез |
| N4 | astra, lead (L1) | major | spec_gap | `auto-form.tsx:956` | проведённый при `update: true, repost: false`: поля редактируемы, записать нельзя | принято: одно правило `update && (!posted || repost)` для полей, toolbar и `handleSave`; обратная комбинация — только чтение (spec, критерий 3). L1 Lead закрыт этим решением |
| N5 | astra | major | pre_existing | `account-form.tsx:97` | правило дня сброса действует при скрытом поле (немесячная квота) — запись невозможна, ошибки не видно | принято: перенос в `fieldRules` спрятал прежнюю общую ошибку |
| N6 | astra | major → отклонено | pre_existing | `lib/api/core.ts:237` | тело записи с ключами входит в строковый ключ `pendingMutationKeys` и остаётся в памяти вкладки после сбоя | отклонено для среза: память той же вкладки, не хранилище и не черновик (требование spec); снимается при сбросе области. Исправление (хеш тела вместо тела) — общий HTTP-клиент, отдельная задача |
| N7 | astra | major | executor_error | `tests/integrations.spec.ts:539` | проверка `localStorage`/`sessionStorage` не видит черновик в памяти; ключ в сценарии вкладок не вводится | принято |
| N8 | astra | minor | executor_error | `tests/document-capabilities.spec.ts:89` | положительная стадия начинается с `page.reload()` | принято |
| N9 | astra | minor | pre_existing | `admin/marked-objects/page.tsx:85` | подписка на стабильные функции store: ссылки, раскрытые до сводки, не перерисуются | принято |
| N10 | astra | minor | executor_error | `docs/systems/posting-engine.md:85` | согласование по `Accept` приписано обоим массовым маршрутам | принято |
| L2 | lead | nit | — | `catalog-list-page.tsx` | «Изменить» скрыт без `update`, открытие для чтения остаётся | записано |
| L3 | lead | nit | tooling_gap | `frontend/next-env.d.ts` | `next dev` переписывает файл после e2e | записано: файл в `consensus_excludes`, возвращается вручную |

## Ответ Astra на отклонённые
N6 — ответ в промпте ревью цикла 2.

## Итог
На доработку: N1, N2, N3, N4, N5, N7, N8, N9, N10 · Записано без доработки: N6 (follow-up), L2, L3 · Статус: rework
