Ты — архитектор ERP в регламенте «Консенсус двух архитекторов». Проведи ревью реализации задачи 038 «Иерархия справочников в метаданных» (номер был 032, переименована; в твоих файлах проектирования он мог остаться). Ты согласовал спецификацию за два раунда: `neon-design-1.json`, `neon-design-2.json`, ответы Lead — `design-discussion.md`.

Исполнитель — Lead, отчёта Sol нет. Матрица «критерий → тест» и самопроверка Lead — в `review-r1-lead.md`. Это материал для проверки, а не истина. Оцени независимо: открой каждый тест и проверь, что он доказывает свой критерий во всех состояниях.

Материал (пути от корня репозитория, каталог задачи `.agents/consensus/tasks/038-catalog-hierarchy-metadata/`):
- спецификация `spec.md` с разделом «Уточнения раунда 2» (N12–N18);
- изменения среза: `slice-r1.patch`. Полный `diff-r1.patch` (278 файлов) включает незакоммиченный WIP вне среза, его не ревьюй;
- журнал проверок: `gates-r1.log`, непокрытые строки: `coverage-r1.txt`;
- самопроверка Lead: `review-r1-lead.md`.

Главное в коде:
- метаданные:
  - `internal/metadata/hierarchy.go`, `registry.go`;
  - `internal/infrastructure/http/v1/{routes_catalogs.go,read_metadata.go}`;
  - `handlers/metadata.go`, `dto/metadata.go`;
  - FLS и CEL: `handlers/policy_rule.go`;
- объявление: `internal/core/entity/catalog_meta.go` (`validate`), `definition.go`;
- запись:
  - `internal/domain/hierarchy.go` (`ValidateHierarchyShape`, `ValidateFolderFixed`, `ParentNotFound`);
  - `internal/domain/service.go` (`authorizeParent`);
  - `internal/infrastructure/storage/postgres/catalog_repo/{hierarchy.go,base.go}`;
  - `internal/core/security/field_masker.go`;
- HTTP и импорт:
  - `internal/infrastructure/http/v1/{auto_dto.go,auto_registration.go,auto_import.go}`;
  - ручные DTO `dto/rate_source.go`, `configurations/crypto/infrastructure/http/cryptohttp/cryptodto/*`;
- фронтенд:
  - `frontend/lib/reference-recents.ts`;
  - `frontend/components/shared/{reference-field.tsx,auto-form.tsx,reference-picker-dialog.tsx,table-part-pick-dialog.tsx}`;
  - `frontend/lib/metadata-columns.ts`;
- тесты:
  - `internal/metadata/hierarchy_test.go`;
  - `internal/core/entity/catalog_meta_test.go`;
  - `internal/core/security/field_masker_test.go` (`TestValidateCreateChecksTheGroupFlag`);
  - `internal/domain/catalog_parent_test.go`;
  - `internal/infrastructure/http/v1/auto_hierarchy_test.go`;
  - `handlers/policy_rule_fields_test.go`;
  - `catalog_repo/hierarchy_policy_integration_test.go`;
  - `cmd/scaffold/hierarchy_integration_test.go`;
  - `frontend/tests/catalog-hierarchy.spec.ts`, `frontend/tests/unit/reference-recents.spec.ts`;
- документация:
  - `docs/METADATA.md` («Стандартные реквизиты справочников»);
  - `docs/systems/extension-api.md` («Иерархия в AutoForm» и абзац о политике репозитория);
  - `docs/systems/data-import.md`;
  - `docs/sdk/CHANGELOG.md` (9.0.0).

Проверь по схеме review-verdict:
- **Полнота.** Есть ли место платформы, где иерархия справочника ещё видна у плоского справочника или где «Группа» может смениться после создания? Ищи по всему коду, не только в патче:
  - DTO, импорт, выгрузка, отборы, сортировка, дерево `GetTree`, CEL, FLS, `/meta`, формы, подбор в табличную часть;
  - другие пути записи в обход `BaseCatalogRepo`.
- **Права.** Можно ли через назначение родителя узнать о существовании скрытой записи? Через сообщение, `details`, время ответа, импорт по коду или наименованию родителя.
- **Конкуренция.** Сохраняются ли проверки неизменности группы и живого родителя под `LockHierarchy` при параллельных записях?
- **Решения проектирования.** Выполнено ли каждое принятое возражение N1–N18?
- **Слои.**
  - правила `internal/architecture`;
  - конфигурации — только через `pkg/sdk`;
  - запись в CHANGELOG 9.0.0.
- **Тесты.** Доказывает ли каждый тест свой критерий? Чего не хватает?
- **Документация.** Точна ли она и полна?

Каждое замечание — с файлом и строкой. То, что ты не можешь проверить запуском, помечай как гипотезу: Lead проверит её опытом. Причину `tooling_gap` ставь, если проблему должны были поймать автоматические проверки, а не исполнитель.
