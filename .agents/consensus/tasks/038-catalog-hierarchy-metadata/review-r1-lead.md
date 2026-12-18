# 038 — самопроверка Lead, цикл 1

Исполнитель среза — Lead (отчёта Sol нет). Срез лежит в рабочем дереве поверх большого незакоммиченного WIP (удаление `BaseDocumentService`/`CurrencyResolver`, мёртвых DTO, `CanonicalizeLegacyV1`, перевод контрагентов и организаций на AutoForm). Поэтому `diff-r1.patch` охватывает 278 файлов. Файлы этого среза собраны в `slice-r1.patch`.

Gates: `gates-r1.log`. Все проверки зелёные, кроме `unit-fe`. Тест `configure.spec.ts › the committed app/ holds no generated file` читает `git ls-files`, а в индексе ещё лежат страницы контрагентов и организаций, удалённые в WIP при переводе на AutoForm. Падение не связано со срезом и исчезнет после коммита удаления.

Первый прогон gates показал два дефекта инструментов, оба исправлены:
- `bin/gates` удалял базы, которые раннер уже удалил после зелёного прогона (`5c7c18f0`), и строка становилась красной. Исправлено на `DROP DATABASE IF EXISTS`.
- В моём файле `integration` кавычки вокруг `-run` попадали в регулярное выражение, и крайние тесты не запускались.

## Матрица критериев

| # | Тест | Доказывает? |
|---|---|---|
| 1 | `internal/metadata` · `TestBindHierarchyPublishesTheCatalogHierarchy` | да |
| 2 | `http/v1` · `TestCatalogHierarchyMetadata`; CEL — `handlers` · `policy_rule_fields_test.go` (`has(doc.parentId)` у валюты невалидно) | да: `/meta/:name`, `/meta/entities`, `BuildReadRegistry`, словарь FLS и CEL |
| 3 | `catalog_repo` · `TestHierarchyWritePolicy/flat`, `/items_only` (интеграционный) | да |
| 4 | там же, `/folder_fixed` | да, в обе стороны и повтор с тем же значением |
| 5 | `cmd/scaffold` · `TestCatalogFolderFlagHTTP` (интеграционный) | да. Тест лежит в `cmd/scaffold`, а не в `http/v1`: там есть стенд объявленного справочника групп `serveDeclared`. `PUT` без `isFolder` → 400 `field=isFolder`, в базе `true`; с `true` → 200; элемент → группа → 400 |
| 6 | `domain` · `TestCatalogParentMustBeReadable`; `catalog_repo` · `/marked_parent` | да: сообщение и `field` скрытого совпадают с несуществующим UUID; элемент в группе, помеченной позже, сохраняется |
| 7 | `core/security` · `TestValidateCreateChecksTheGroupFlag` | да |
| 8 | `core/entity` · `TestDefinitionValidateHierarchy` | да, плюс правило «плоский — нулевое значение» |
| 9 | `http/v1` · `TestAutoShapeHierarchy`; `cmd/scaffold` · `TestCatalogFolderFlagHTTP` (`parent.name` в GET и списке) | да |
| 10 | `cmd/http-contracts -check` (gates `contracts`) | да; ручные DTO пяти плоских справочников без `parentId`/`isFolder` |
| 11 | `catalog_repo` · `/flat_filters` | да |
| 12 | `cmd/scaffold` · `TestCatalogImportHierarchy` | да: «Группа» у групп с `folderParentOnly`, «Родитель» у `items_only` с вложенным элементом. Обновление группы по коду с «да» → updated=1; с пустой ячейкой → ошибка строки 2. Несопоставленная колонка не трогает признак: обновление начинается с записанной записи (`auto_import.go:418`) |
| 13 | Playwright `tests/catalog-hierarchy.spec.ts` (4 сценария) + `tests/unit/reference-recents.spec.ts` | да. Путь отличается от spec: каталога `tests/e2e/` нет, сценарии лежат в `tests/` (файл `e2e` задачи исправлен). Покрыто: только группы; группа «А» с «Б» в выпадающем списке, в «Недавних» и в «Показать все…»; клик по колонке-ссылке не шлёт `orderBy`; бейдж без переключателя; сохранение группы с `isFolder:true`; копия группы → `POST` с `isFolder:true` без `id`; очистка родителя → `null` |

## Самопроверка изменённого кода

- `catalog_repo/hierarchy.go` `withHierarchyWrite`: ветка `!meta.Hierarchical` внутри иерархической ветки была мёртвой, потому что `r.hierarchical` берётся из того же `CatalogMeta`. Удалена.
- Непокрытое в `coverage-r1.txt` по срезу:
  - `withHierarchyWrite:37-38` — иерархичная модель без `ParentAccessor`, ошибка программиста;
  - `:55-56` — ошибка `GetByID`;
  - `requireLiveParent:115-116` — ошибка чтения родителя;
  - `ValidateHierarchy:83-84,99`, ветки глубины, были и до среза.
  - `AbsentHierarchyFields:43-46` покрыто модульным `policy_rule_fields_test.go`, а файл покрытия собран по интеграционным.
- Остальные строки `coverage-r1.txt` (`auto_dto.go pair`, `read_metadata.go ResolveMetadata`, `AutoDocument.Build`) — WIP составных ссылок и типизированных частей, не этот срез.
- `ParentNotFound` для RLS и CEL: сервис отвечает одинаково на «скрыт» и «нет». Репозиторий отвечает NotFound на несуществующий UUID в `ValidateHierarchy`. До него сервис доходит только с видимым родителем, поэтому различия наружу нет.
- Порядок проверок в репозитории: форма → неизменность группы → цикл и глубина (только при смене родителя) → пометка нового родителя. Перенос ветки с `MaxDepth` проверяет детей только при обновлении.
- Фронтенд:
  - `excludeSubtreeOf` не входит в ключ «Недавних», а сам элемент фильтруется из них в `offeredRecents`;
  - `reference-picker-dialog` сортирует только колонки с `sortable !== false`;
  - `table-part-pick-dialog` не строит дерево для `items_only` и плоских;
  - у кнопки очистки ссылки появился `aria-label="Очистить"`.

## Вне среза (известные красные WIP)
Интеграционные `http/v1`, которые падали до задачи: `TestFieldOptionsHTTP`, `TestTypedRefRecorderRule`, `TestTypedRefManualServices`, `TestTypedRefFinalMovements`, `TestTypedRefRegisterLockOrder`.
