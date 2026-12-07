# Задача 017, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/017-catalog-lock/spec.md`. Задача — системно убрать взаимоблокировки загрузки справочника из файла: две загрузки одного справочника между собой и загрузка видов цен с записью из формы. Решение: блокировка уровня справочника в платформе (исключительная и разделяемая, аналог управляемых блокировок 1С). Загрузка берёт её первой, хук видов цен — при каждой записи, читатели видов цен — разделяемую.

Контекст. Стадия MVP: клиентов нет, совместимость не держим. Начальное состояние кода: `main` после 016 и исправление N1 ревью 015, которое лежит в рабочем дереве и будет закоммичено до реализации. Его суть: `price_type.BeforeSave` блокирует пару валют основного вида цен в отсортированном порядке (`lockMains`, `Reader.Currency`, 409 при смене валюты между чтением и блокировкой строки). Тест — `TestPriceTypeMainsSwapCurrencies`. Срез 017 заменяет это одной блокировкой справочника.

Прочитай:
- спецификацию и опыт Lead с рекомендательными блокировками: `.agents/consensus/tasks/017-catalog-lock/design-discussion.md`;
- замечание N1 ревью 015: `.agents/consensus/tasks/015-price-types/neon-review-1.json`;
- загрузку: `internal/infrastructure/http/v1/auto_import.go` (`run`, `importRow`), `docs/systems/data-import.md`; точки сохранения строк — `internal/infrastructure/storage/postgres/tx_manager.go`, `internal/domain/service.go` (как `Create`/`Update` открывают вложенные транзакции);
- существующие блокировки платформы: `internal/infrastructure/storage/postgres/catalog_repo/hierarchy.go` (`LockHierarchy`), `internal/infrastructure/storage/postgres/command_repository.go` (`lock_timeout`, `55P03`), `ref_deleter_repo.go` (`lockMarked`), `catalog_repo/integration.go` (`LockIntegrationConfiguration`), `docs/systems/transactions.md`;
- виды цен и их читатели: `configurations/trade/domain/catalogs/price_type/model.go`, `infrastructure/storage/postgres/price_type_repo/repo.go`, `domain/catalogs/contract_trade/model.go`, `domain/documents/customer_order/state.go`, `domain/documents/price_setting/model.go`, `content/register.go`, `content/price_type_integration_test.go`, `content/contract_price_type_integration_test.go`;
- SDK: `pkg/sdk/postgres/catalog_repo/catalog_repo.go`, `pkg/sdk/sdk.go`, `docs/sdk/CHANGELOG.md`;
- скилл `metapus-architecture` (`.agents/skills/metapus-architecture/SKILL.md`).

Оцени:
1. **Системность.** Правильна ли иерархия «блокировка справочника → ключи хуков → строки» и правило для хуков и пакетной записи. Нет ли решения проще или вернее: сортировка строк файла, двухфазная загрузка с хуком «до загрузки», повтор при `40P01`, `SERIALIZABLE`. Отвергнутые варианты — в разделе «Решения».
2. **Платформа.** API `LockCatalog`/`LockCatalogShared`: место, ключ (класс и oid таблицы), обязательная транзакция. Загрузка с `lock_timeout` 10 с и 409 `IMPORT_IN_PROGRESS`: место кода ошибки, возврат `lock_timeout`, поведение при `dryRun`. Совместимость с `LockHierarchy` и точками сохранения строк.
3. **Виды цен.** Блокировка справочника при каждой записи вместо пары валют. Разделяемая в `Get`/`Main` плюс `FOR SHARE` строки. Нет ли новой взаимоблокировки: повышение «разделяемая → исключительная» в одной транзакции (заказ или договор, который потом пишет вид цен? импорт?), пометка удаления, удаление помеченных, проведение заказа и установки цен, загрузка договоров против загрузки видов цен.
4. **Сквозные механизмы.** Полнота таблицы: что упущено.
5. **Критерии и тесты.** Докажут ли они утверждения, особенно 2, 3, 6, 7, детерминированно и без зависаний. Чего не хватает.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, ….
