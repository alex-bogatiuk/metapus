Ты — архитектор ERP в регламенте «Консенсус двух архитекторов». Это второй цикл ревью задачи 038 «Иерархия справочников в метаданных». В первом цикле (thread `review-r1`, твой вердикт `neon-review-1.json`) ты вернул реализацию на доработку с замечаниями N1–N10. Lead принял все. Решения по каждому — в `review-r1.md`.

Материал (каталог задачи `.agents/consensus/tasks/038-catalog-hierarchy-metadata/`):
- основное: `diff-r2-delta.patch` — изменения с прошлого цикла. Полный `diff-r2.patch` включает незакоммиченный WIP вне среза и нужен только для контекста;
- `review-r1.md` — что сделано по каждому замечанию;
- `gates-r2.log` — зелёный, кроме `unit-fe › the committed app/ holds no generated file`: проверка читает индекс git, а удалённые в WIP страницы ещё в нём;
- `integration-r2.log` — теперь с полным `./cmd/scaffold/` и `./configurations/crypto/...`;
- `coverage-r2.txt`;
- `spec.md`.

Где смотреть исправления:
- **N2:**
  - `internal/infrastructure/http/v1/dto/integration.go`;
  - `configurations/crypto/infrastructure/http/cryptohttp/cryptodto/crypto_rpc_endpoint.go`;
  - `internal/infrastructure/http/v1/catalog_ownership.go` (`checkHierarchyContracts`);
- **N3:**
  - `catalog_repo/base.go` (`SetDeletionMark`);
  - тест `hierarchy_policy_integration_test.go/marking_waits_for_a_writer`;
- **N4:**
  - `auto_import.go` (`lookupReference`);
  - тест `cmd/scaffold/hierarchy_integration_test.go` (`TestCatalogImportParentAccess`);
  - `newDeclaredRouter` принимает `secure`;
- **N5, N6:**
  - `internal/domain/service.go` (`List`, `GetTree`);
  - тест `internal/domain/catalog_parent_test.go` (`TestCatalogHierarchyReadsHonourAccess`);
- **N7:**
  - `auto_hierarchy_test.go`, `handlers/policy_rule_fields_test.go`;
  - `reporting/compiler/hierarchy_test.go`;
  - `catalog_repo/hierarchy_policy_integration_test.go`, `cmd/scaffold/hierarchy_integration_test.go`;
- **N8:** `docs/METADATA.md`, `docs/systems/extension-api.md`;
- **N9:**
  - `contracts/spec/entity.go`, `route_helpers.go`;
  - `CatalogRouteHandler.Hierarchical`, `handlers/catalog.go`, `domain/service.go`;
- **N10:** `frontend/components/shared/reference-picker-dialog.tsx`.

Для N3, N4, N5 и N6 Lead проверил тесты контрольными прогонами: с откатом исправления тест красный.

Проверь по схеме review-verdict:
- закрыто ли каждое из N1–N10 полностью;
- не внесли ли исправления новых дефектов:
  - fail-closed импорта для путей без сервиса прав чтения;
  - реентерабельность advisory lock в `SetDeletionMark` при вызове из сервиса;
  - 403 у дерева при запрете `parent_id`;
  - `/tree` у справочников, зарегистрированных через SDK;
- доказывают ли новые тесты свои утверждения;
- нет ли оставшихся мест, где иерархия видна у плоского справочника.

Каждое замечание — с файлом и строкой. Непроверенное запуском помечай как гипотезу.
