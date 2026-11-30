# 001 — ревью Lead, цикл 1 (написано до чтения ревью Neon)

Gates r1 зелёные: build, vet, arch, tests, lint, contracts, typecheck (`gates-r1.log`). Интеграционные `-run Extension ./cmd/scaffold/...` зелёные, тесты действительно выполняются (`integration-r1.log`, `-v`: TestExtensionReferences, подтест import). Отчёта Sol нет: ход прерван лимитом Codex на финальных проверках.

Сверка с критериями приёмки:
1. Объявление — `checkReference`, проверки binding/display, отказ на документ в `referenceTables`; unit-тесты на каждый случай. Закрыт.
2. Ответы — `autoRef.extension` и `value()` через `valueOf`; интеграционный тест: элемент, список, дерево, документ, экспорт XLSX, FLS. Закрыт.
3. Запись — `OptionalID`, 400 на нулевой UUID, `INVALID_REFERENCE` с `details.field` (в том числе для именованного FK `order_brand`), FLS, repost с `null`. Закрыт.
4. Фильтры — `BuildExtensionCondition` с `missingIsNull`; unit- и интеграционный тест eq/in/neq/isNull/isNotNull на объекте без строки. `enrichRefFields` пропускает поля расширения. Закрыт.
5. Загрузка — `OptionalID` в `convert`, `matchByCode`. Закрыт.
6. Граф ссылок — `isExtension`, `ownerColumn`, самоссылки, псевдонимы через `GetEntityByRefType`; `deleteLayer` удаляет строки расширений до основной таблицы (откат при `errDeletionRaced`, как у частей); A ↔ B удаляется. Закрыт.
7. Контракты — unit-тесты генератора. Закрыт.
8. Форма — Playwright-тест `form-draft.spec.ts`. Закрыт.
9. Архитектура — `pkg/sdk` не тронут, исключений нет. Закрыт.

| # | Важность | Причина | Файл | Замечание |
|---|---|---|---|---|
| L1 | minor | executor_error | `internal/infrastructure/http/httpvalue/optional_id.go` | У `OptionalID` нет `MarshalJSONTo`: если запрос когда-нибудь сериализуют (журнал, черновик), выйдет внутренняя форма `{"Value":…,"Set":…}`. |
| L2 | nit | executor_error | `internal/infrastructure/http/contracts/generator.go:241` | `z.guid()` вместо принятого в проекте `z.uuid()`; отказ на нулевой UUID держится отдельным `refine`. |
| L3 | nit | spec_gap | `docs/systems/configuration-layers.md` («Файловая карта») | Нет `httpvalue/optional_id.go` и `filter/builder.go`. |
| L4 | minor | spec_gap | `frontend/components/shared/auto-form.tsx:292` | `null` при очистке теперь уходит и для необязательных ссылок объектов базы, а не только расширений. Для `*id.ID` это верно и даже лучше, чем `""`, но спецификация об этом не говорила явно, и в документации это не отражено. |

Вердикт Lead: blocker'ов и major нет; L1–L4 — без возврата исполнителю.
