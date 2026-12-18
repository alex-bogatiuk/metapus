Ты — архитектор ERP в регламенте «Консенсус двух архитекторов». Оцени черновик спецификации платформенного среза `.agents/consensus/tasks/038-catalog-hierarchy-metadata/spec.md`: иерархия справочника в метаданных (`/meta`) и в универсальной форме AutoForm.

Особенность задачи: часть среза (G0) Lead уже реализовал в рабочем дереве до задачи. Пользователь просит проверить, что учтено всё, что относится к иерархическим объектам метаданных. Поэтому оцени и сделанное (G0), и предложенные доработки (G1–G5), и границу «Что не входит». Рабочее дерево содержит много другой незакоммиченной работы — смотри только файлы, названные ниже и в спецификации.

Прочитай код:
- сделанное: `internal/metadata/hierarchy.go`, `internal/metadata/hierarchy_test.go`, `internal/metadata/registry.go` (поле `Hierarchy`, `ToFilterMeta`), `internal/infrastructure/http/v1/routes_catalogs.go` (вызов `BindHierarchy`, `refEndpoints`), `frontend/components/shared/auto-form.tsx` (строки 225–360, 485–500, 1030–1050);
- модель иерархии: `internal/core/entity/catalog_meta.go`, `internal/core/entity/catalog.go`, `internal/domain/hierarchy.go`, `internal/domain/service.go`, `internal/infrastructure/http/v1/auto_dto.go` (строки 130–175), `internal/infrastructure/storage/postgres/catalog_repo/base.go` (фильтры, `hierarchical`), `internal/infrastructure/storage/postgres/filter/builder.go` (`in_hierarchy`), `internal/infrastructure/http/v1/handlers/catalog.go` (`GetTree`, `isFolder`, `parentId`);
- соседние потребители: `internal/infrastructure/http/v1/read_metadata.go`, `internal/infrastructure/storage/postgres/ref_finder_repo.go` (около 323), `frontend/components/shared/table-part-pick-dialog.tsx`, `frontend/components/shared/reference-field.tsx`, `frontend/lib/group-tree.ts`;
- иерархичные справочники: `internal/domain/catalogs/counterparty/{definition.go,model.go}`, `configurations/trade/domain/catalogs/item/model.go`.

Документы: `docs/METADATA.md` (стандартные реквизиты справочников), `docs/systems/extension-api.md` (AutoForm, подбор групп, раздел про hierarchy policy), `docs/systems/filtering.md`, `docs/systems/auth-security.md`, `docs/systems/data-import.md`, `docs/systems/reporting-system.md`, `docs/systems/marked-deletion.md`.

Оцени по схеме design-verdict:
- **Полнота.** Что ещё должно быть учтено для иерархических справочников в метаданных и универсальных формах и списках? Сравни с 1С (иерархия групп и элементов, «Создать группу», «Использование» реквизитов для группы и элемента, «Выбор групп и элементов» в полях ввода, «Переместить в группу», вывод списка деревом / иерархически), SAP (material groups, hierarchy nodes) и ERPNext (Item Group, Customer Group с `is_group` и nested set). Какие пункты «Что не входит» на самом деле нужны в этом срезе, без чего он некорректен, а какие верно отложены?
- **Правило G3** («Группа» фиксируется при создании): верно ли оно доменно, что ломает (импорт, копирование, API-клиенты), как в 1С/ERPNext (ERPNext разрешает снять `is_group`, если нет детей).
- **Публикация в метаданных:** форма `hierarchy {type, folderParentOnly}`, удаление `parentId`/`isFolder` из метаданных плоского справочника, сохранение маркера `referenceType "parent"`. Что сломается у потребителей метаданных (FLS, отчёты, импорт, CEL, списки)?
- **Фронтенд:** фильтр `is_folder` по имени колонки, исключение поддерева через `id nin_hierarchy`, поведение `ReferenceField` с фильтром (последние выбранные, «Показать все…»).
- **Слои и правила** `.claude/skills/metapus-architecture`, `internal/architecture`.
- **Тесты:** доказывают ли критерии заявленное во всех состояниях.
- **Сквозные механизмы:** что пропущено или отвечено неверно.

Каждое возражение — с файлом и строкой. Факты, которые ты не можешь проверить запуском, помечай как гипотезу: Lead проверит их опытом.
