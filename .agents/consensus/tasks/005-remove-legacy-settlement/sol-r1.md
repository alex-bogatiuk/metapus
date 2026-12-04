## Сделано

- Удалил старый регистр взаиморасчётов, его модели, сервис, репозиторий и миграцию `00004`. Версия платформенной схемы — 10. [Миграции](/Users/alexandrbogatiuk/GolandProjects/metapus/db/migrations/README.md)
- Убрал встроенный регистр из движка проведения и сборки маршрутов документов. Движения подключённых регистров хранятся в `MovementSet.Extensions`. [Движок](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/domain/posting/engine.go) · [Маршруты](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/http/v1/routes_documents.go)
- Обновил SDK до 4.0.0, `trade` до 2.0.0 и требование `automotive` к версии базы до 2.0.0. Удалил `GetLineCount` из документов и описал порядок перехода при первом production-релизе. [CHANGELOG SDK](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/sdk/CHANGELOG.md) · [Правила SDK](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/sdk/README.md)

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/infrastructure/storage/postgres/migration` · `TestFreshSchemaHasNoLegacySettlementRegister` | На пустой БД с криптоконфигурацией `Run` возвращает версию 10. В текущей схеме отсутствуют таблицы, три функции и пользовательские триггеры старого регистра. История платформы ровно `[0,1,2,3,5,6,7,8,9,10]`. |
| 2 | `./internal/infrastructure/storage/postgres/migration` · `TestRunAllFreshCryptoLifecycleSchema`, `./internal/core/version` · `TestExpectedSchemaVersionMatchesPlatformMigrations`, `./db` · `TestEmbeddedMigrationsAreConsistent` | `DownTo(0)` всех подключённых историй очищает схему, повторный `Up` восстанавливает её. Максимальная версия платформенных миграций совпадает с `ExpectedSchemaVersion`, встроенные источники миграций читаются. |
| 3 | `./internal/domain/posting` · `TestNewEngineHasNoBuiltInRegisters` | После `NewEngine(nil)` списки visitors и recorders пусты. В цикле проведения, перепроведения и отмены без регистра `IsEmpty` возвращает `true` и вызовов регистра нет. С подключённым регистром `IsEmpty` возвращает `false`, движения версий 1 и 2 записываются через `Extensions`, границы сторно — 2 и 3. |
| 4 | `./internal/infrastructure/http/v1` · `TestDocumentRoutesBuildTheDefaultEngine` | При `PostingEngine == nil` регистрация документа получает созданный движок. Без модулей провайдеров нет. С двумя модулями она получает ровно их провайдеров в порядке установки, оба модуля получают тот же движок. |
| 5 | `./configurations/trade/content` · `TestSettlementsFollowRepostAndUnpost`, `TestGoodsReceiptMovesWarehouseStock`, `TestMonthClosingCostsSalesAtTheMonthsAverage`<br>`./configurations/automotive/content` · `TestCustomerOrderGoodsAutomotive` | В `trade` проверены остатки расчётов покупателей и поставщиков, запасы и себестоимость при проведении, перепроведении и отмене. В `automotive` заказ с реквизитами надстройки и заказ без них проходят весь цикл. Перепроведение заменяет движение, отмена удаляет его. |
| 6 | `./pkg/sdk` · `TestCompatible`, `./internal/architecture` · `TestSDKIsAFacade`, `./internal/configuration` · `TestAnAddOnRunsOnlyOnACompatibleBase`<br>`./configurations/trade/content`, `./configurations/automotive/content`, `./internal/configuration/crypto/content`, `./internal/configuration/none` · тесты контрактов конфигураций | SDK принимает 4.0.0 и отвергает 3.14.0 и 4.1.0. `CheckStack` отдельно отвергает базу и надстройку на SDK 3.x, принимает надстройку для базы 2.0.0 на базе 2.0.0 и отвергает базу 1.x. Все четыре конфигурации объявляют ровно 4.0.0 и проходят `CheckAPIVersion`. Проверены фактические версии `trade` и требования `automotive`. |
| 7 | `./internal/architecture` · `TestPlatformMigrationsHaveNoAccumulationRegisters` | Платформенные SQL-миграции не создают таблиц `reg_*_movements` или `reg_*_balances`. В отдельной копии `HEAD` тест ожидаемо отклонил обе таблицы из `00004`. |

## Проверки

- `go build ./...`, `go vet ./...`, `go vet -tags integration ./...` — прошли.
- `go test -short ./internal/{architecture,core,domain/posting,infrastructure,configuration}/... ./pkg/sdk/... ./configurations/... ./db/...` — прошли тесты 124 пакетов. Дополнительный набор из `unit` тоже прошёл.
- `golangci-lint run ./...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — прошёл для всех четырёх конфигураций.
- `make check-configurations` — прошли сборки Go и фронтенда всех четырёх конфигураций.
- `go test -tags integration -p=1 -count=1 -v -run '^Test(RunAll|FreshSchema|RunMoves|RunRefuses|PlatformPermission)' ./internal/infrastructure/storage/postgres/migration/...` — прошли 9 тестов на PostgreSQL.
- `go test -tags integration -p=1 -count=1 -v ./configurations/trade/... ./configurations/automotive/...` — прошёл.
- `git diff --check` — прошёл.

## Отступления

- Среда разрешает только чтение в `.agents/skills/`. Обновление дорелизных правил в двух файлах скилла осталось заблокировано. Правила внесены в документацию SDK, миграций и разработки. [SKILL.md](/Users/alexandrbogatiuk/GolandProjects/metapus/.agents/skills/metapus-architecture/SKILL.md) · [boundaries.md](/Users/alexandrbogatiuk/GolandProjects/metapus/.agents/skills/metapus-architecture/references/boundaries.md)
- Расширил существующие тесты конфигураций сверх перечня файлов спецификации, чтобы критерии 5 и 6 проверяли весь цикл заказа в `automotive` и точные версии SDK во всех конфигурациях.

## Вопросы к архитекторам

- Нет.