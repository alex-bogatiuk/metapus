# Задача 009, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/009-frontend-legacy/spec.md`. Задача убирает legacy-ветки фронтенда: документ без capabilities («можно всё»), отчёт без дерева полей, строковый `validate` формы рядом с `fieldRules`, разбор JSON вместо SSE в массовом действии по фильтру.

Контекст. Стадия MVP: клиентов и стенда нет. Слои совместимости запрещены (`.agents/rules/GLOBAL.md` §0, `docs/reference/development-rules.md` §0). Форматы внешних систем — их контракт.

Прочитай:
- `frontend/components/shared/catalog-list-page.tsx`, `auto-list.tsx`, `frontend/hooks/useDocumentBatchActions.ts`, `frontend/lib/api/core.ts:400-450`, `frontend/lib/sse-fetch.ts`, `frontend/stores` (метаданные);
- `internal/infrastructure/http/v1/routes_documents.go`, `read_metadata.go`, `handlers/metadata.go`, `internal/metadata/registry.go`, `internal/infrastructure/http/contracts/spec/entity.go:136`;
- `internal/infrastructure/http/v1/handlers/document.go:810-960` (`BatchActionByFilter`, sync и stream), `docs/systems/posting-engine.md`;
- `frontend/hooks/useReportPage.ts`, `frontend/components/shared/report-page.tsx`, `frontend/lib/report-filter-adapter.ts`, `frontend/types/report-meta.ts`, `frontend/lib/schemas/report-metadata.ts`, `internal/domain/reports/contract/types.go`, `internal/infrastructure/reporting/compiler/meta_builder.go`, `discovery.go`, `docs/systems/reporting-system.md`;
- `frontend/hooks/useCatalogForm.ts`, `useFormValidation.ts`, формы `frontend/app/(main)/catalogs/counterparties/`, `frontend/app/(main)/admin/automation-rules/`, `frontend/components/integrations/pool-form.tsx`, `account-form.tsx`, `frontend/lib/counterparty-form.ts`, `frontend/lib/automation-rule-form.ts`;
- тесты `frontend/tests/unit/` (запуск — `npm run test:unit`, Playwright).

Оцени:
1. Полноту: нет ли других веток фронтенда, которые ждут старую форму этих же данных (capabilities, дерево полей, ответ массового действия, `validate`), и мест, где документ получает метаданные не через `registerDocumentMetadata`.
2. Решение оставить серверный JSON-режим `batch-action-by-filter` как согласование по `Accept`, а не слой совместимости.
3. «Отсутствующая capability — запрет»: не ломает ли это сценарии, где метаданные ещё грузятся или сущность не документ.
4. `AvailableFields` без `omitempty` и требование непустого дерева: может ли датасет законно иметь пустое дерево.
5. Перевод `validate` на `fieldRules`: не теряются ли формо-уровневые проверки (например, «реестр провайдеров не загружен» в `pool-form`).
6. Критерии приёмки: докажут ли тесты утверждения, не пропущены ли состояния.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, …
