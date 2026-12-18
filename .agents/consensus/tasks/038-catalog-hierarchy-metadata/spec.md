# 038 — Иерархия справочника: модель, метаданные, форма

> План: запрос пользователя после перевода «Контрагентов» и «Организаций» на AutoForm · Статус: agreed (раунд 2)

## Зачем
Контрагенты и организации больше не имеют своих форм: их рисует AutoForm по `/meta`. До этой задачи метаданные не говорили, иерархичен ли справочник. Поэтому AutoForm показывал «Родитель» текстовым полем, а у плоских справочников — «Родитель» и «Группа», которые API не принимает (`auto_dto.go:149`). Проверка (раунд 1 с Neon, опыты Lead) нашла дыры в самой модели иерархии:
- `PUT` пустой группы без `isFolder` молча делает её элементом;
- элемент можно сделать группой;
- родитель проверяется в обход RLS/CEL;
- плоский справочник через ручной DTO может записать `parentId`.

Срез делает иерархию справочника корректной на всех путях записи и публикует её в метаданных так, чтобы универсальная форма и подбор работали без знания конкретного справочника.

Иерархичны сейчас «Контрагенты» (платформа) и «Номенклатура» (`trade`): «группы и элементы», родитель — только группа.

## Что входит

**Метаданные**
- **M1 (сделано до задачи, G0).**
  - `metadata.HierarchyRule{type, folderParentOnly}` и `EntityDef.Hierarchy`: `internal/metadata/hierarchy.go`, `registry.go:185`.
  - `BindHierarchy` при регистрации метаданных справочника (`routes_catalogs.go:88`): иерархичный получает `Hierarchy`, плоский теряет `parentId`/`isFolder`, `items_only` теряет `isFolder`, поля надстройки не трогаются.
- **M2.** `InspectReadMetadata` (`read_metadata.go`) тоже вызывает `BindHierarchy`, сразу после `MustBindParts`. Так реестр чтения (`BuildReadRegistry`, словарь FLS `FieldPolicyVocabulary`, компилятор отчётов) согласован с реестром формы. Ручной путь `organization_id.parentId` в отчёте (`compiler/resolver.go:248`) получает отказ, как любое неизвестное поле. Дерево полей отчёта и раньше скрывало `parentId`/`isFolder` у всех справочников (`compiler/discovery.go:128-135`), это не меняется.
- **M3.** `/meta/entities` (`dto.EntitySummaryResponse`, `handlers/metadata.go`) публикует `hierarchy`. `TablePartPickDialog` загружает дерево групп только при `hierarchy.type == "groups_and_items"`, а не на каждом справочнике.
- **M4.** Словарь CEL-правил (`handlers/policy_rule.go` `Fields`, а также `docFields`, которым проверяются сохраняемые правила) у справочника без `hierarchy` не содержит `parentId`/`isFolder`, у `items_only` — `isFolder`. Тот же принцип, что и в M1: источник — `HierarchyRule`.

**Модель и запись (правила держит репозиторий, сервис их не дублирует)**

`BaseCatalogRepo.withHierarchyWrite` (`catalog_repo/hierarchy.go`) — единая точка, через которую пишут сервис, импорт и прямые вызовы (`docs/systems/extension-api.md:255`).
- **W1. Плоский справочник:** запись с `ParentID != nil` или `IsFolder == true` → ошибка валидации (`field=parentId` / `field=isFolder`). Сейчас при `!r.hierarchical` проверки нет. Ветка `!meta.Hierarchical` в `HierarchyValidator` мертва (`service.go:72-75`), её переносим сюда.
- **W2. `items_only`:** `IsFolder == true` → ошибка `field=isFolder`.
- **W3. «Группа» задаётся при создании (`groups_and_items`).** Для существующего объекта — того, что под `LockHierarchy` читается по `GetByID` — смена `IsFolder` в любую сторону → ошибка `field=isFolder`. Проверка «группа с детьми остаётся группой» (`hierarchy.go:56`) поглощается этим правилом.
  - Доменно — как в 1С «Группы и элементы»: группа и элемент создаются разными командами и не меняются.
  - Главный закрываемый риск — элемент, на который уже ссылаются документы и регистры, становится группой. Опыт E4: сейчас `PUT` элемента с `isFolder:true` → 200.
- **W4. Родитель виден пользователю и не помечен на удаление.**
  - Сервис (`CatalogService` при создании и при смене `parentId`) проверяет родителя через `AuthorizeRead`. Нечитаемый — та же ошибка «parent not found», что и несуществующий: без оракула существования.
  - Родитель, помеченный на удаление, отклоняется при назначении: новый объект или смена `parentId`. Объекты, уже лежащие в группе, которую пометили позже, не трогаются.
  - RLS — дело сервиса, потому что знает пользователя он; пометку удаления проверяет репозиторий.
- **W5. FLS записи `is_folder`:** `is_folder` убирается из `_createEnvelopeFields` (`field_masker.go:219`). Создание группы (`true`) проверяется политикой записи; `false` и так пропускается как нулевое значение (`field_masker.go:259`).
- **W6. `entity.Definition.Validate()`** проверяет `Hierarchy`:
  - иерархия только у справочника;
  - `HierarchyType` — один из двух известных;
  - `MaxDepth >= 0`;
  - `FolderAsParentOnly` только при `groups_and_items`.

**HTTP и DTO**
- **H1. `items_only` не принимает `isFolder`.** `auto_dto.go:149` добавляет `isFolder` в тело только при `groups_and_items`.
- **H2. Представление родителя.** `autoFields.refDisplays` (`auto_dto.go:293`) даёт `ParentID` иерархичного справочника ключ самого справочника, как `OwnerID` — ключ владельца. Ответы GET и списков несут `parent: {id, name, code}`, колонка «Родитель» в AutoList и в «Показать все…» показывает имя.
- **H3. Ручные DTO плоских справочников без иерархии.** Из `dto/rate_source.go` и crypto `cryptodto/{blockchain_network,wallet,merchant,crypto_provider_account}.go` удаляются `parentId`/`isFolder`, вместе с их отображением в модель и ответ. MVP без совместимости (`no-production-yet`). Без этого W1 превратит их в ловушку 400.
- **H4. Репозиторий плоского справочника** не принимает `parent_id`/`is_folder` в отборе и сортировке; `items_only` не принимает `is_folder` (`catalog_repo/base.go:94-115`). Делается после M3, чтобы подбор не слал `is_folder` плоским.
- **H5. Импорт** (`auto_import.go:124-128`, `lookupReference`): подпись «Группа» и поиск родителя среди групп — только при `groups_and_items` + `FolderAsParentOnly`, иначе подпись «Родитель» и поиск без условия `is_folder`. Пустая ячейка сопоставленной колонки «Это группа» при обновлении по коду, как любая сопоставленная ячейка, записывает нулевое значение. Для существующей группы это ошибка строки по W3.

**Форма (AutoForm, `ReferenceField`)**
- **F1 (сделано до задачи, G0).** Поле `referenceType == "parent"` при `meta.hierarchy` — `ReferenceField` на собственный эндпоинт. При `folderParentOnly` — фильтр `is_folder = true` и подсказка «Выберите группу…».
- **F2. Без себя и своего поддерева.** Новое свойство `ReferenceField` `excludeSubtreeOf?: string`:
  - добавляет к запросам списка и поиска условие `{field:"id", operator:"nin_hierarchy", value}`;
  - не входит в ключ «Недавних»: ключ строится только из статического `filter`;
  - из «Недавних» перед показом убирает запись с этим `id`. Потомки, если они там окажутся, отклонит сервер: проверка цикла (`detectCycle`).
  - Форма существующего объекта передаёт свой `id`.
  - `ReferencePickerDialog` («Показать все…») получает то же условие.
- **F3. «Группа» в форме.**
  - Переключатель `isFolder` редактируется только в новой форме.
  - У существующей группы в панели формы — бейдж «Группа», как статус документа (`auto-form.tsx` около 1115); переключателя нет.
  - Копирование (`?copyFrom`) переносит `isFolder` в новую форму, и до первой записи его можно переключить.
- **F4. Сортировка в «Показать все…».** `ReferencePickerDialog` не сортирует по колонкам-ссылкам, как AutoList (`metadata-columns.ts:209`). Опыт E2: `orderBy=parent` → 400.

## Уточнения раунда 2 (N12–N18, все приняты)
- **N12.** `AutoCatalog.Build` / `referenceTables` (`auto_registration.go:366-402`) всегда знают самоссылку справочника, `known[def.Key] = def`, даже без `FactoryRegistry`. Иначе H2 обрушит сборку на `ParentID`. В проверки входит `TestCatalogPresenterMasksEveryResponseAndReauthorizesReplay` (`handlers`, интеграционный).
- **N13.** W6 также отклоняет ненулевые `HierarchyType`, `MaxDepth` и `FolderAsParentOnly` при `Hierarchical == false`. Тестовые объявления приводятся к правилу: `cmd/scaffold/main_integration_test.go:949` получает `HierarchyType: groups_and_items, FolderAsParentOnly: true`, остальные — по результатам прогона. `./cmd/scaffold/...` входит в проверки, включая интеграционный `TestDeclaredCatalogLoadsItemsFromAFile`.
- **N14.**
  - W4 (RLS) проверяет только непосредственного родителя и только при создании или смене `parentId` (сравнение с `current` в `Update`). `getByID` для `detectCycle`/`calculateDepth` остаётся сырым `repo.GetByID`.
  - `withHierarchyWrite` получает `isUpdate`. На `Update` существующий объект читается под `LockHierarchy`, W3 проверяется до `ValidateHierarchy`. Пометка родителя (W4) проверяется при создании или смене родителя. `readTree` нужен только при `MaxDepth > 0 && isUpdate && parentChanged`.
  - В плоской ветке W1 модель без `ParentAccessor` пропускается (тестовые модели `hard_delete_test.go`, `keyset_integration_test.go`).
  - Критерий 6 дополняется: неизменный нечитаемый родитель не мешает `Update`; видимый родитель с нечитаемым дедом разрешён.
- **N15.** F3 скрывает `isFolder` у существующего объекта только из отображаемых полей. В теле `PUT` (`buildCatalogFormPayload`, `catalog-form-payload.ts`) он остаётся. E2E критерия 13: открыть существующую группу, изменить наименование, записать → 200, бейдж «Группа» на месте.
- **N16.** Общий помощник фильтрует «Недавние» по `excludeSubtreeOf` и в `fetchOptions`, и при показе. Пустой остаток «Недавних» запускает запрос первых записей с сервера; модульный тест это проверяет.
- **N17.** M4 убирает поля иерархии синхронно из `Fields`, `Sample` и `docFields`, включая ветку `"*"`. `TestPolicyRuleFieldsEndpoint` проверяет, что у плоской валюты их нет.
- **N18.**
  - H3 правит `frontend/tests/network-color.spec.ts` и моки `exchange-rates.spec.ts`.
  - H4 сужает `filterFields`, `validCols` и `orderCols` по `entity.CatalogMeta`: в `NewCatalogRepoForDefinition` или с передачей `CatalogMeta` в конструктор.
  - Параметр `isFolder` списка (`base.go:328`) действует только при `groups_and_items`.

## Что не входит
Каждый пункт — отдельная задача; Lead предложит их пользователю в таком порядке.
1. **«Выбор групп и элементов» в ссылочных полях** (1С `ВыборГруппИЭлементов`). Обычная ссылка на справочник «группы и элементы» — в шапке документа, в ячейке табличной части, в реквизите справочника — сейчас позволяет выбрать группу, и сервер это не проверяет. Нужны фильтр по умолчанию «только элементы» по `hierarchy` из `/meta/entities` и серверная проверка ссылки. Только вставка из буфера и сканер (`table-part-editor.tsx:680, 977`) отбрасывают группы. Первая по важности: после этого среза группы легко создавать.
2. **Иерархия в отборах и отчётах:**
   - эндпоинт отбора «Родитель» — из `RoutePrefix` в `ToFilterMeta`, а не из общей карты `refEndpoints`;
   - операторы «В группе» / «Не в группе» в `FilterSidebar` и `ColumnFilterDialog`;
   - `buildHierarchyCondition` с учётом колонки: `parent_id in_hierarchy` сейчас включает саму группу, `nin_hierarchy` проверяет `id IS NULL` вместо `parent_id IS NULL`;
   - 400 для `in_hierarchy` по плоскому справочнику и документу, вместо ошибки SQL;
   - проверка FLS `parent_id` для иерархических операторов по `id`;
   - «Номенклатура.Родитель» и «В ИЕРАРХИИ» в отчётах.
3. **Реквизиты групп** (1С «Использование: для группы / для элемента»). Сейчас группа контрагентов обязана иметь «Тип» и «Юр. форму» (`counterparty/model.go:99-110`), а форма группы показывает все реквизиты элемента.
4. **Команды списка:** «Создать группу» с `parentId` текущей группы, «Переместить в группу», дерево групп в AutoList (заготовка вкладки «Группы» — `filter-sidebar.tsx:58, 500-506`).
5. **Пометка удаления непустой группы:** каскад на подчинённые, как `markOwnedBranch`, или запрет. Сейчас `readTree` (`catalog_repo/base.go:908`) скрывает живых детей помеченной группы из дерева.
6. `MaxDepth` в метаданных: его проверяет сервер, у текущих справочников он не задан.

## Решения
- **Источник правды** — `entity.Definition.Hierarchy`. Метаданные (M1–M4), DTO (H1), репозиторий (W1–W3, H4) и импорт (H5) выводят поведение из него, а не из Go-типа модели: `Catalog` встраивает `ParentID`/`IsFolder` во все справочники (`docs/METADATA.md:136`).
- **Маркер `referenceType "parent"` сохраняется.** Это маркер самоссылки, на него опираются поиск ссылок (`ref_finder_repo.go:323`) и `refEndpoints`.
- **W1–W3 в репозитории, а не в сервисе:** по `extension-api.md:255` прямые записи соблюдают ту же политику, а `withHierarchyWrite` уже держит `LockHierarchy` и читает дерево. W4 (RLS) — в сервисе: только он знает пользователя.
- **Почему `PUT` без `isFolder` — ошибка, а не «оставить как было» (ответ на N1).** `PUT` автоматического DTO заменяет реквизиты модели целиком: пропущенный реквизит обнуляется (`applyAutoRequest`, `auto_dto.go:437-445`). Исключения — служебные данные с собственной семантикой: `code` (`service.go:614`), `attributes`, табличные части и поля надстройки. `isFolder` — реквизит, а не служебные данные; особая семантика для него сделала бы API непоследовательным. Общее ограничение, а не новое: профиль FLS, скрывающий `is_folder` на чтение без парной политики записи, не восстановит `true` через `RestoreMaskedFields` (`field_masker.go:445`), и W3 даст 400. После W3 пропуск `isFolder` у группы даёт явную ошибку 400 вместо нынешнего тихого превращения в элемент (опыт E1). AutoForm всегда шлёт `isFolder`. Импорт копирует сохранённые поля в запрос (`auto_import.go:414-419`), поэтому несопоставленная колонка «Это группа» значение не меняет.
- **Имя колонки в фильтре** (`is_folder`, `id`): расширенный фильтр справочника принимает имена колонок (`filter/builder.go:118`), как диалог подбора (`table-part-pick-dialog.tsx:141`).

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции, существующие данные | Схема не меняется. W1–W3 действуют на новые записи. Существующие строки плоских справочников с `parent_id`/`is_folder` не исправляются: в сидах `db/` их нет. Плоские справочники crypto писали их через H3-DTO, поэтому до задачи там мог оказаться `is_folder = true`. Такая строка после W1 не пройдёт следующую запись. Gates прогоняют интеграционные тесты crypto, данных стенда P001 это не касается: стенд пересоздаётся. |
| HTTP API, пропуск/`null`, контракты | `/meta/{name}` и `/meta/entities`: `hierarchy`. У плоских нет `parentId`/`isFolder` в `fields`. Ответы иерархичных справочников: `parent`. `PUT` со сменой или пропуском `isFolder` у группы → 400 (W3). H1, H3: поля уходят из тел. Контракты пересобираются. |
| Формы и списки фронта | F1–F4. Очистка родителя → `null` (необязательная ссылка). Черновики форм хранят `parentId` строкой. Колонка «Родитель» — с именем (H2). У плоских справочников колонок «Родитель»/«Группа» нет. |
| Права: FLS, RLS | W4: родитель только читаемый. W5: создание группы проверяется политикой записи. FLS проверяет поля по `FieldPolicyVocabulary` из `def.Fields` (`field_policy.go:32`): у плоских справочников исчезают «Родитель»/«Группа» в выборе полей FLS. Существующих политик с этими полями у плоских в сидах нет. |
| Фильтры, поиск в списке | H4: у плоских нет отбора и сортировки по `parent_id`/`is_folder`. F2 использует `id nin_hierarchy`, этот путь построителя работает верно (опыт в раунде 1). Остальная иерархия в отборах вынесена (пункт 2 «Что не входит»). |
| Поиск ссылок, связанные документы | Не затрагивает: маркер `"parent"` у иерархичных сохранён. |
| Удаление помеченных | W4 запрещает новые ссылки на помеченную группу. Каскад и запрет пометки непустой группы — пункт 5 «Что не входит». |
| Загрузка XLSX | H5. Список полей импорта строится из `shape.create`, а не из `/meta` (`auto_import.go:93`), поэтому H1 сам убирает «Это группа» у `items_only`. |
| Проведение, регистры | Не затрагивает напрямую. W3 закрывает превращение используемого в регистрах элемента в группу. |
| Хуки, outbox, автоматизации | M4: словарь CEL. События несут объект, их формат не меняется. |
| Отчёты | M2. Иерархия в отчётах — пункт 2 «Что не входит». |
| Печатные формы | Не затрагивает: печать справочников не строится по иерархии. |
| Транзакции и конкурентная запись | W3 читает прежнее `is_folder` под `LockHierarchy` в транзакции записи. Гонки смены «Группы» нет: блокировка общая для иерархии справочника. |
| Многоарендность | Не затрагивает: метаданные конфигурации, а не тенанта. |
| `pkg/sdk` | `entity.Definition.Validate()` (W6) — ядро, которое SDK реэкспортирует. Новое отклонение некорректного объявления меняет поведение публичного API. Запись 9.0.0 в CHANGELOG ещё не выпущена: она коммитится вместе с незакоммиченной работой, поэтому строка добавляется туда, без новой версии. |

## Файлы
| Файл | Что |
|---|---|
| `internal/metadata/hierarchy.go`, `hierarchy_test.go`, `registry.go` | M1 (есть) |
| `internal/infrastructure/http/v1/routes_catalogs.go` | M1 (есть) |
| `internal/infrastructure/http/v1/read_metadata.go` | M2 |
| `internal/infrastructure/http/v1/dto/metadata.go`, `handlers/metadata.go` | M3 |
| `internal/infrastructure/http/v1/handlers/policy_rule.go` | M4 |
| `internal/infrastructure/storage/postgres/catalog_repo/hierarchy.go`, `base.go` | W1–W3, W4 (пометка удаления), H4 |
| `internal/domain/hierarchy.go`, `internal/domain/service.go` | W1 (мёртвая ветка), W4 (RLS) |
| `internal/core/security/field_masker.go` | W5 |
| `internal/core/entity/definition.go` | W6 |
| `internal/infrastructure/http/v1/auto_dto.go` | H1, H2 |
| `internal/infrastructure/http/v1/dto/rate_source.go`, `configurations/crypto/infrastructure/http/cryptohttp/cryptodto/*.go` и их хендлеры | H3 |
| `internal/infrastructure/http/v1/auto_import.go` | H5 |
| `frontend/components/shared/{auto-form,reference-field,reference-picker-dialog,table-part-pick-dialog}.tsx` | F1–F4, M3 |
| контракты фронта (`types/generated`, `lib/generated`, `configuration/*/types/generated`) | пересборка |
| `docs/sdk/CHANGELOG.md` | строка в 9.0.0 (W6) |
| `docs/METADATA.md`, `docs/systems/extension-api.md`, `docs/systems/data-import.md` | документация |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | `BindHierarchy`: иерархичный — правило; плоский — без `parentId`/`isFolder`; `items_only` — без `isFolder`; поля надстройки и документ не тронуты | `./internal/metadata` · `TestBindHierarchyPublishesTheCatalogHierarchy` | 4 определения: `Hierarchy` и точный список имён полей |
| 2 | Реестры HTTP и чтения согласованы | `./internal/infrastructure/http/v1` · `TestCatalogHierarchyMetadata` (новый, по образцу `catalog_ownership_test.go`) | Для иерархичного и плоского справочника, у каждого есть поле надстройки: `/meta/:name`, `/meta/entities` (`hierarchy`), `BuildReadRegistry` (те же поля и `Hierarchy`), `FieldPolicyVocabulary` без `parentId`/`isFolder` у плоского, CEL `Fields` без них у плоского |
| 3 | Плоский справочник не пишет иерархию; `items_only` не пишет `isFolder` | `./internal/infrastructure/storage/postgres/catalog_repo` · интеграционный `TestHierarchyWritePolicy/flat`, `/items_only` | `Create` и `Update` через репозиторий: `ParentID` у плоского → ошибка `field=parentId`; `IsFolder` у плоского и `items_only` → `field=isFolder`; без них — успех |
| 4 | «Группа» не меняется после создания, в обе стороны, через репозиторий | там же, `/folder_fixed` | Новая группа и новый элемент создаются. Пустая группа → элемент: ошибка `field=isFolder`. Элемент → группа: ошибка. Повторная запись с тем же значением: успех |
| 5 | Через HTTP пропуск `isFolder` у группы не превращает её в элемент | `./internal/infrastructure/http/v1` · интеграционный `TestCatalogFolderFlagHTTP` | Группа: `PUT` без `isFolder` → 400, в базе `is_folder = true`. `PUT` с `isFolder:true` → 200. Элемент: `PUT` с `isFolder:true` → 400 |
| 6 | Родитель: нечитаемый по RLS = несуществующий; помеченный — отклоняется при назначении | `./internal/domain` · `TestCatalogParentMustBeReadable` (новый, модульный) и `catalog_repo` · `TestHierarchyWritePolicy/marked_parent` | RLS: текст и `details` ошибки совпадают с ответом на несуществующий UUID. Пометка: новый элемент в помеченную группу → ошибка; элемент, уже лежащий в группе, которую пометили позже, сохраняется без смены родителя |
| 7 | FLS: создание группы проверяется политикой записи | `./internal/core/security` · тест `field_masker` | Политика записи без `is_folder`: создание с `is_folder=true` → отказ, с `false` → успех |
| 8 | `Definition.Validate` отклоняет некорректную иерархию | `./internal/core/entity` · `TestDefinitionValidateHierarchy` | Иерархия у документа, неизвестный тип, `MaxDepth < 0`, `FolderAsParentOnly` при `items_only` → ошибка; два корректных объявления → успех |
| 9 | DTO: `items_only` без `isFolder`; иерархичный отдаёт `parent` | `./internal/infrastructure/http/v1` · `TestAutoShapeHierarchy` (новый) и интеграционный в `TestCatalogFolderFlagHTTP` | Набор записываемых полей `items_only` без `isFolder`. GET элемента контрагентов с родителем: `parent.name` — имя группы, в списке — тоже |
| 10 | Ручные DTO плоских справочников без иерархии | `go run ./cmd/http-contracts -check` + `TestHTTPContract*` crypto | В контрактах `rate_source`, `blockchain_network`, `wallet`, `merchant`, `crypto_provider_account` нет `parentId`/`isFolder` |
| 11 | Плоский репозиторий не принимает отбор и сортировку по иерархии | `catalog_repo` · `TestHierarchyWritePolicy/flat_filters` | `is_folder eq` и `orderBy=parent_id` у плоского → ошибка валидации; у иерархичного → успех |
| 12 | Импорт: подпись и поиск родителя по режиму; обновление группы по коду | `./internal/infrastructure/http/v1` · интеграционный `TestCatalogImportHierarchy` | `groups_and_items`: колонка «Группа», родитель ищется среди групп. Обновление существующей группы по коду с «Это группа» = «да» → успех, с пустой ячейкой → ошибка строки `isFolder`. Тестовое объявление `items_only` (как в существующих тестах иерархии): подпись «Родитель», родитель — любой элемент |
| 13 | Форма: родитель — только группы, без себя и поддерева; «Недавние» не текут и не предлагают себя; «Показать все…» с тем же условием и без сортировки по ссылкам; «Группа» только в новой форме; бейдж у существующей группы; копирование группы; очистка родителя | Playwright `tests/e2e/catalog-hierarchy.spec.ts` (новый, файл `e2e`) + модульный `tests/unit/reference-field-recents.spec.ts` | E2E: новая форма — в списке только группы; форма группы «А» с подгруппой «Б» — нет ни «А», ни «Б»; группа «А», ранее выбранная родителем в другой карточке, отсутствует в «Недавних» своей формы; «Показать все…» без «А»/«Б»; у существующей группы нет переключателя и есть бейдж «Группа»; копия группы — новая группа; очистка «Родителя» записывает `null`. Модульный: ключ «Недавних» не зависит от `excludeSubtreeOf` |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/...
go test -short ./internal/metadata/... ./internal/core/... ./internal/domain/... ./internal/infrastructure/... ./internal/platformcontent/... ./configurations/... ./pkg/sdk/...
go run ./cmd/http-contracts -check
cd frontend && npm run typecheck && npm run lint && npm run test:unit
```

Интеграционные (`integration`):
```
-run 'HierarchyWritePolicy|CatalogFolderFlagHTTP|CatalogImportHierarchy|CatalogHierarchy|CatalogPresenterMasksEveryResponse|DeclaredCatalogLoadsItemsFromAFile|Hierarchy' ./internal/infrastructure/storage/postgres/catalog_repo/ ./internal/infrastructure/http/v1/... ./cmd/scaffold/
```
В `http/v1` до задачи уже красные 5 тестов WIP (`TestFieldOptionsHTTP`, `TestTypedRef*`). Они не относятся к срезу, поэтому файл `integration` запускает только тесты среза. Плюс полный прогон интеграционных тестов crypto: H3, W1.

## Документация
- `docs/METADATA.md`, «Стандартные реквизиты справочников»:
  - `hierarchy` в `/meta`;
  - у плоских справочников нет «Родителя»/«Группы»;
  - «Группа» задаётся при создании и не меняется;
  - родитель — читаемый и не помеченный.
- `docs/systems/extension-api.md`: AutoForm — выбор родителя, бейдж группы; политика иерархии в репозитории (W1–W3); `Definition.Validate` (W6).
- `docs/systems/data-import.md`: «Группа»/«Родитель» по режиму; обновление группы по коду.
- `docs/sdk/CHANGELOG.md`: строка W6 в 9.0.0.
