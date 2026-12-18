# 038 — ревью, цикл 1

Gates: `gates-r1.log`. Красный только `unit-fe › the committed app/ holds no generated file`: в индексе git ещё лежат страницы, удалённые в WIP; проверка пройдёт после коммита. Интеграционные тесты: catalog_repo, cmd/scaffold (выборочно), handlers. Покрытие: `coverage-r1.txt`. Diff: `slice-r1.patch` (срез), `diff-r1.patch` (со всем WIP). Ревью Lead: `review-r1-lead.md`. Neon: `neon-review-1.json`, вердикт rework.

## Матрица критериев
См. `review-r1-lead.md`. Neon (N7) показал, что критерии 2, 3, 5, 6, 11 и 12 доказаны не во всех состояниях. Тесты дополнены в цикле 2.

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| 1 | neon | major | executor_error | `gates-r1.log` | Gates прогнаны до последних правок; интеграционные тесты crypto не запускались | принято: в `integration` добавлены `./cmd/scaffold/` целиком и `./configurations/crypto/...`, gates r2 на финальном дереве |
| 2 | neon | major | spec_gap | `dto/integration.go:47`, `cryptodto/crypto_rpc_endpoint.go:55` | Три плоских справочника отдают `parentId`/`isFolder` через встроенную модель | принято: ответы с явными полями. Добавлена `checkHierarchyContracts` (паника при регистрации, как у `checkOwnerContracts`); именно она нашла все три. Моки поправлены |
| 3 | neon | major | executor_error | `catalog_repo/base.go:868` | Прямой `SetDeletionMark` не берёт `LockHierarchy` и гоняется с `requireLiveParent` | принято, проверено опытом: без блокировки пометка проходит мимо открытой записи (`marking_waits_for_a_writer` красный), с блокировкой ждёт |
| 4 | neon | major | spec_gap | `auto_import.go:lookupReference` | Нет FLS на `is_folder`; `Limit(2)` до CEL; без сервиса прав чтения проверки пропускаются (fail-open) | принято, проверено опытом: при одной пачке из 2 строк видимая группа за двумя скрытыми CEL не находится. Теперь fail-closed, FLS `is_folder`, пачки по 128 по `id` до двух видимых (`TestCatalogImportParentAccess`) |
| 5 | neon | major | pre_existing | `domain/service.go:428` | `?parentId=`/`?isFolder=` обходят FLS чтения | принято: поля добавлены в проверку политики; тест с контролем |
| 6 | neon | major | pre_existing | `domain/service.go:467` | `GetTree(rootId)` раскрывает скрытый корень; FLS `parent_id` не проверяется | принято: скрытый корень отвечает как несуществующий, без чтения `parent_id` — 403; тест с контролем |
| 7 | neon | major | executor_error | тесты критериев 2, 3, 5, 6, 11, 12 | Не все состояния доказаны | принято: items_only и поле надстройки в `TestCatalogHierarchyMetadata`; `TestReportPathsFollowCatalogHierarchy` (отчёт не видит `parentId` плоского); items_only и `"*"` в CEL; `Update` в `/flat` и `/items_only`; пустая группа; CEL и скрытый элемент-родитель (`TestCatalogHierarchyReadsHonourAccess`); фильтры и сортировка items_only и плоского; колонка ошибки, несопоставленная «Это группа», родитель-элемент |
| 8 | neon | minor | executor_error | `extension-api.md:43,129`, `METADATA.md` | Неточности документации | принято |
| 9 | neon | minor | pre_existing | `contracts/spec/entity.go:112` | `/tree` и `<Name>TreeResponse` у плоских справочников | принято: маршрут и контракт только при `Hierarchy.Hierarchical` (`CatalogRouteHandler.Hierarchical`) |
| 10 | neon | nit | executor_error | `reference-picker-dialog.tsx:456` | Значок сортировки у несортируемой колонки | принято |
| 11 | lead | minor | executor_error | `catalog_repo/hierarchy.go` | Мёртвая ветка `!meta.Hierarchical` | исправлено до ревью Neon |
| 12 | lead | minor | executor_error | `tests/catalog-hierarchy.spec.ts` | Копия группы не проверялась записью | исправлено до ревью Neon |

## Итог
На доработку: #1–10 (выполнено в цикле 2). Статус: rework → цикл 2.
