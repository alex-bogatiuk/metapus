# Задача 021, дизайн, раунд 1

Оцени черновик спецификации среза «Подчинённые справочники (владелец)»: `.agents/consensus/tasks/021-subordinate-catalogs/spec.md`.

Прочитай:
- план: `docs/automotive/architecture.md` (разделы 3, 6, 7) — потребители: марка → модель → комплектация, синонимы бренда;
- `docs/systems/configuration-layers.md`, `docs/systems/marked-deletion.md`, `docs/systems/data-import.md`, `docs/systems/crud-pipeline.md`, `docs/systems/transactions.md`, `docs/systems/auth-security.md`;
- код: `internal/core/entity/` (`Definition`, `Catalog`, код и серии), `internal/domain/service.go` (`CatalogService`, `SetDeletionMark`), `internal/infrastructure/http/v1/auto_registration.go`, `factory_registry.go`, `points.go`, `auto_import.go`, `internal/metadata/`, `internal/infrastructure/storage/postgres/catalog_repo/base.go`, `frontend/components/shared/auto-form.tsx`, `reference-field.tsx`, `frontend/lib/option-access.ts`;
- ближайший аналог: договор с обязательной ссылкой на контрагента — `internal/domain/catalogs/contract/`.

Особо проверь:
1. Поведение 1С при установке и снятии пометки удаления у владельца: что происходит с подчинёнными элементами, помеченными раньше вручную. Нужен ли признак каскадной пометки.
2. Уникальность кода в пределах владельца и серия кодов: совместимо ли с текущей генерацией кодов и сообщением о дубликате.
3. Порядок блокировок каскада и его согласование с удалением помеченных и загрузкой.
4. Права и RLS в каскаде.
5. Достаточность критериев приёмки: доказывает ли каждый тест утверждение во всех состояниях.
6. Что из «Что не входит» на самом деле нужно, чтобы срез был полезен и проверяем.

Отвечай по схеме `design-verdict.json`. Замечания нумеруй A1, A2, …; у каждого — важность, возражение, предложение и доказательство (файл:строка или источник).
