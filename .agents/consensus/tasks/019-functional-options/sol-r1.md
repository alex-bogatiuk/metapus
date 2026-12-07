## Сделано

- Добавил дескрипторы, зависимости и сервис функциональных опций. PostgreSQL хранит значения отдельно для каждого тенанта, сериализует изменения и фиксирует аудит в той же транзакции. [Домен](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/domain/options/service.go) · [Репозиторий](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/storage/postgres/options_repo.go) · [Миграция 00010](/Users/alexandrbogatiuk/GolandProjects/metapus/db/migrations/00010_functional_options.sql)
- Подключил объявление опций и `.Option(opt)` к реестру. Проверка создания охватывает справочники, документы, ввод на основании и импорт. API `/options`, метаданные и ошибки строк импорта включены в сгенерированные контракты. [Реестр](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/http/v1/options.go) · [Маршруты](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/http/v1/routes_system.go) · [Контракты](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/http/contracts/system.go)
- Поднял версию SDK до 5.5.0. Обновил документацию опций, транзакций, настроек, импорта, SDK и план «Автобизнеса». [Фасад](/Users/alexandrbogatiuk/GolandProjects/metapus/pkg/sdk/registry/registry.go) · [Опции](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/systems/configuration-layers.md) · [План](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/automotive/architecture.md)

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/domain/options` · `TestNewOptionRejectsMisuse`<br>`./internal/infrastructure/http/v1` · `TestOptionDeclarationRejectsMisuse` | Паники содержат ключ для четырёх недопустимых форматов и длины 65, пустой и пробельной подписи, `nil`-настройки и зависимости, дубля в одном и двух `DependsOn`. Мутация входного и возвращённого срезов не влияет на дескриптор. Реестр отклоняет нулевой, платформенный и клиентский слои, `nil`-реестр и `nil`- и нулевой дескрипторы, повтор ключа тем же или другим экземпляром, отсутствующую, чужую или объявленную в неподходящем слое зависимость, выключенную по умолчанию зависимость включённой опции и регистрацию после `ResolvePoints`. |
| 2 | `./internal/infrastructure/http/v1` · `TestEntityOptionMustBeDeclared` | И справочник, и обёрнутый документ отклоняют `Option(nil)`, повторный вызов, привязку после регистрации, необъявленную опцию и другой дескриптор того же ключа. Реальные функции регистрации маршрутов записывают ключ в обе `EntityDef` и в `CreateBasedOnDef` цели. |
| 3 | `./internal/domain/options` · `TestEffective` | Сравнивается полная карта действующих значений для defaults, переопределённых строк, выключенного родителя и середины цепочки из трёх опций. Строка неизвестного ключа отсутствует в результате. |
| 4 | `./internal/domain/options` · `TestServiceSet` | Для цепочки `a → b → c` проверяются оба кода запрета, только прямые соседи и их порядок при нескольких ключах. Повтор значения с сохранённой строкой и без неё не пишет строку и аудит. Скрытая `b=true` исправляется при явном выключении и при включении `a`. Проверены порядок записей, `OPTION_NOT_FOUND`, контекст блокировки, пользователь и событие `key/from/to` для каждой записи. |
| 5 | `./cmd/scaffold` · `TestFunctionalOptionGatesCreation` | Выключенная опция даёт 422 с `details.option` при создании элемента, черновика и документа с проведением. Таблицы пусты, хуки из `Configure` не вызваны. Импорт без `matchByCode` отвечает при занятой блокировке справочника, предпросмотр доступен, основание отклоняется даже при отсутствующем источнике. После `PUT /options` все три создания дают 201. После выключения проверены чтение списков, элемента, черновика и проведённого документа, обновление, `PostAndSave` сохранённого черновика версии выше 1, перепроведение, отмена, проведение и пометка объектов на удаление. Основание из выключенной опции во включённую заполняется. Импорт обновляет существующий код, а файл с новым кодом получает ошибку строки и откатывает предыдущее обновление. Все три новых создания снова дают 422. |
| 6 | `./cmd/scaffold` · `TestFunctionalOptionAPI` | Серверная регистрация маршрутов, реальные сессии, MFA и журнал. GET сравнивает порядок, слой, подпись, значения и массивы зависимостей базы и надстройки, включая пустой реестр. PUT проверяет оба ответа 422 с ключами, 404, 400 для пропуска и `null`, `FORBIDDEN` до step-up, отказ администратору без подтверждения, повтор без смены `updated_at` и нового события. Опция меняется только у тенанта A. SQL подтверждает пользователя и данные аудита, а ошибка записи журнала откатывает значение. |
| 7 | `./internal/infrastructure/storage/postgres` · `TestOptionWritesSerialize` | `pg_blocking_pids` показывает очередь B за A, после коммита B читает значение A. В REPEATABLE READ callback не вызывается и блокировки нет. `Set` без опционной блокировки отклоняется и внутри обычной транзакции. В обоих порядках гонки сервиса проверены код проигравшего запроса и обе сохранённые строки. |
| 8 | `./internal/configuration` · `TestStackDeclaresOptions` | `Compose` возвращает опции базы и надстройки в этом порядке. Та же надстройка поверх базы без объявления зависимости вызывает панику с обоими ключами. |
| 9 | `./internal/configuration/none` · `TestPlatformServiceRoutesHaveWireContracts`<br>`./internal/infrastructure/http/v1/handlers` · `TestEntitiesSummaryCarriesOption` | Маршруты из серверной регистрации сверены с платформенной картой контрактов. JSON списка и детального чтения содержит `option` у привязанной сущности и пропускает поле у обычной. |
| 10 | `./internal/core/version` · `TestExpectedSchemaVersionMatchesPlatformMigrations`<br>`./internal/infrastructure/storage/postgres/migration` · `TestEachMigrationDirectionIsOneGooseStatement`, `TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL`<br>`./pkg/sdk` · `TestCompatible`<br>`./internal/architecture` · `TestSDKIsAFacade` | Версия схемы 10 совпадает с последней платформенной миграцией, оба направления перевода схемы проходят проверки формата и DDL. Проверены SDK 5.5.0, совместимость с предыдущими минорными версиями и граница фасада. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошла. Go предупредил о запрете записи в кэш метаданных модулей, команды завершились с кодом 0.
- `go test -short ./internal/architecture/...` — прошла.
- `go test -short -race ./internal/domain/options/... ./internal/infrastructure/http/v1/... ./internal/configuration/... ./internal/metadata/... ./internal/core/version/... ./internal/infrastructure/storage/postgres/migration/... ./pkg/sdk/...` — прошла.
- `golangci-lint run ./internal/... ./pkg/sdk/... ./cmd/scaffold/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — контракты всех четырёх конфигураций совпали.
- `make check-configurations` — сборка Go, проверка типов и сборка фронтенда прошли для `none`, `crypto`, `trade` и `automotive`.
- `go test -tags integration -p=1 -count=1 -v -run '^(TestFunctionalOption.*)$' ./cmd/scaffold/` — оба теста прошли на PostgreSQL `localhost:55432` с DSN из спецификации.
- `go test -tags integration -p=1 -count=1 -v -run '^(TestOptionWritesSerialize)$' ./internal/infrastructure/storage/postgres/` — тест и все подтесты прошли на том же кластере.
- `git diff --check` — прошла.

## Отступления

- В §8 спецификация запрашивает алиасы кодов опций, а в §10 отдельно перечисляет `CodeOptionDisabled`. В `pkg/sdk/apperror` экспортировал все четыре кода по §8.

- Политика файловой системы отклонила запись в `.agents/consensus/tasks/019-functional-options/sol-r1.md`. Отчёт сохранён в корне рабочего каталога.

## Вопросы к архитекторам

- Нет.
