# 009 — ревью Lead, цикл 2

Gates r2: первый прогон красный — два e2e движений/связанных документов при разрешённом флаге: в `next dev` StrictMode повторяет эффекты, тест считал запросы точно (Sol проверял production-сборкой в Docker). Lead заменил сравнение на набор уникальных путей (`document-capabilities.spec.ts:448`), повторный прогон зелёный: Go, контракты, typecheck, lint, 241 unit, e2e 54 passed. Покрытие Go: 7 изменённых строк с операторами, все покрыты.

## По замечаниям цикла 1
- N1: `compiler.go` — `VALIDATION_ERROR` «report has no selectable fields» до сборки SQL; `aggregation.go` дополнительно запрещает выбор через вложенный путь `FilterOnly`-ссылки. `TestReportProjectionRequiresSelectableFields` — код, сообщение, 400, отсутствие `FilterOnly` в SQL. Закрыто.
- N2: `allowsDocumentCreation(caps, copying)` проверяется в эффекте до чтения источника и в рендере; `useAutoFormDraft(restoreDraft)` не отдаёт кешированный черновик без права создания. Закрыто.
- N3: страницы ждут `loading` store, канонический `routePrefix`, флаг через `hasDocumentCapability`; `useCallback` по `basePath`. Закрыто.
- N4: `supportsExistingSave = update && (!posted || repost)`; `formReadOnly`, `canSaveCurrent` и `handleSave` выводятся из него. Закрыто.
- N5: правило дня сброса только при `monthly`; в запросе для остальных — `1`. Закрыто.
- N7–N10: закрыто тестами и правкой документа.

## Замечания
- L1 (nit): `movements`/`related` — до первого запуска загрузки метаданных store имеет `loaded: false, loading: false`, и страница может на кадр показать «недоступны» вместо «Загрузка». Проверка по `loaded` дала бы вечную загрузку при ошибке. Не блокирует: запросов нет, после загрузки — верное состояние.
- L2 (nit, pre_existing, вне среза): `postCurrentDocument` при `update: true, repost: false` проводит черновик через `POST /post`, не записывая несохранённые правки. Поведение прежнее; для follow-up.
- L3 (вопрос к Astra): `startRead()` теперь только для существующего документа и копии/основания (раньше — всегда). `beginRead` лишь увеличивает `readId`; для новой формы без источника `finishRead` не вызывался и раньше. Регрессий в e2e нет, но `save-return.spec.ts` в gates не входит (Sol прогонял его отдельно: 12 passed).

Blocker/major нет.
