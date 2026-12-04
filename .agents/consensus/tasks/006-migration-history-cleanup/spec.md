# 006 — История миграций без следов прошлого

> План: анализ устаревшего кода перед первым production-релизом, группа 1 · Статус: agreed (раунд 1, Astra; ответы — `design-discussion.md`)

## Зачем
Продукт на стадии MVP: клиентов, развёрнутого стенда и данных, которые надо сохранить, нет (владелец, 2026-12-04). Правило стадии (`.agents/rules/GLOBAL.md` §0, `docs/reference/development-rules.md` §0) запрещает слои совместимости, инструменты переноса старых данных и пропуски в нумерации. В подсистеме миграций и учёта тенантов остались такие следы:
- перенос общей истории goose (`adoptSharedHistory`);
- нумерация крипто с `00006` («наследие общей истории») и пропуск платформенной версии 4 после задачи 005;
- нумерация справочников «из прошлых версий» при миграции (`BackfillCatalogCodes`);
- приём тенанта с пустой конфигурацией («зарегистрирован до того, как конфигурации записывались»);
- ремонт метабазы, созданной «до goose», и миграции метабазы, которые добавляют колонки `ALTER`-ом;
- переносы старых данных внутри исходных SQL крипто и AML;
- три имени одного DSN тестового кластера.

Срез убирает их и закрепляет непрерывную нумерацию тестом, чтобы система вышла в первый релиз с чистой историей.

## Что входит
1. **Без переноса общей истории.** Из `internal/infrastructure/storage/postgres/migration/runner.go` удаляются `adoptSharedHistory`, `checkConfigurationHistory`, `copyHistory`, `sharedVersionTable`, `sharedPlatformVersion`, тип `sharedRow` и абзац о переносе в комментарии пакета. `ensureHistory` в своей транзакции под advisory lock `metapus_migrations` сама создаёт таблицу через goose `database.Store` и пишет версию 0 (N9). Удаляется `TestRunMovesTheSharedHistoryToItsTables`.
2. **Платформа без пропуска.** `db/migrations/00005…00010` → `00004…00009` (`git mv`). `version.ExpectedSchemaVersion` = 9.
3. **Крипто с `00001`.** `db/configuration/crypto/00006…00009` → `00001…00004`. `cryptoschema.ExpectedVersion` вычисляется из файлов (станет 4). Ссылки на номера соседних файлов внутри SQL и Go-комментариев обновляются (`00007_crypto_outbound.sql:1105,1136`, `provider_balance_workflow_service.go:23`, `migration/runner.go:259` и др. — N11).
4. **Переносы данных внутри исходного SQL удаляются** (N5): `INSERT INTO reg_crypto_reorg_compensations … SELECT … FROM reg_crypto_security_incidents` (крипто-core, «old reorg movements… after rollout») и заполнение `reg_crypto_aml_inventory_positions`/`reg_crypto_aml_inventory_queue` из `reg_crypto_aml_wallet_baselines`, `doc_crypto_payments` и `sys_crypto_aml_routing_scopes` (AML, раздел «Seed data»). На свежей базе источники пусты. Sol ищет `INSERT … SELECT` в `-- +goose Up` всех историй и в отчёте перечисляет найденные с решением: перенос существующих данных — удалить; заполнение из только что объявленного справочника (seed) или заполнение таблиц надстройки при установке на действующую базу (`db/configuration/automotive/00001_automotive_items.sql:20`) — оставить.
5. **Метабаза — одна миграция с итоговой схемой** (N4, N5). `db/meta/00002_tenant_configuration.sql` и `00003_tenant_addon.sql` удаляются; `tenants` в `00001_tenants.sql` объявляется целиком: `configuration VARCHAR(63) NOT NULL CHECK (configuration ~ '^[a-z][a-z0-9_]{0,39}$')` без пустого значения по умолчанию, `configuration_schema_version`, `addon` (пустая строка — штатное «без надстройки»), `addon_schema_version`, комментарии колонок. Из `00001` уходят ремонт «первой версии init-meta вне goose» (`ADD COLUMN IF NOT EXISTS`, `UPDATE … provisioned_at`, `DO $$ … chk_tenants_status`) и `IF NOT EXISTS` во всём файле: строгий DDL, ограничение статуса — в `CREATE TABLE`. Стандартная таблица goose метабазы (`goose_db_version`) остаётся: другая база, одна история.
6. **Тенант всегда знает свою конфигурацию** (N4). Удаляется приём пустой конфигурации: `belongsTo` (`internal/bootstrap/tenant/tenant.go:437`), условие в `Provisioner` (`internal/core/tenant/provisioning.go:56`), `configuration IN ('', $n)` в `tenantdb/registry.go:274,326` (остаётся `configuration = $n`; `addon IN ('', $n)` — штатное подключение первой надстройки — остаётся), комментарии контракта `Registry`/`Tenant` и их тесты. Часть `TestTenantProvisioningPostgres` с `UPDATE tenants SET configuration = ''` удаляется; вместо неё — проверка, что метабаза отвергает пустую конфигурацию (`CHECK`).
7. **Без нумерации старых справочников** (N1, N7). Удаляются `migration.WithCatalogCodes`, `BackfillCatalogCodes`, `CatalogCodeBackfill`, `catalog_codes.go` и его интеграционный тест, `options.catalogs` и импорт `entity`, который был нужен только ей (`migration/permissions.go:27`), шаг `[catalog codes]` в `Run`, опция в `configuration.MigrationOptions` и функция `configuration.CatalogDefinitions`. Обход сервиса справочников закрывается: `catalog_repo.CreateKeylessAccount` (`internal/infrastructure/storage/postgres/catalog_repo/integration_lookup.go:98`, через SDK `pkg/sdk/postgres/catalog_repo`) отвергает пустой и пробельный `code` до `INSERT` (ошибка `apperror` валидации).
8. **Одно имя DSN тестового кластера** (N3): `METAPUS_TEST_ADMIN_DSN`. Исчезают `TENANT_POSTGRES_TEST_URL` и `METAPUS_TEST_INTEGRATIONS_DSN` (`cmd/integration-test/main.go:36-41,169-171`, `main_test.go`, `migration/history_integration_test.go`, `postgres/tenant_provisioning_integration_test.go`, `integration_repo/runtime_integration_test.go:27`, `crypto_integration_repo/fixture_integration_test.go:27`, `docs/operations/integration-accounts.md:239`, `docs/howto/add-rpc-provider.md:92`). `testsupport.NewSecurityTenants` создаёт базы через `METAPUS_TEST_ADMIN_DSN` (сейчас предпочитает DSN рабочей базы). DSN самих рабочих баз (`METAPUS_TEST_DATABASE_DSN`, `METAPUS_TEST_MIGRATION_DSN`) остаются — у них другое назначение. Lead сам правит `.agents/consensus/bin/gates`.
9. **Непрерывная нумерация как правило** (N10). Одна функция проверки (в `db`, например `CheckContiguousVersions(name string, source fs.FS) error`): отсортированные пятизначные префиксы файлов `*.sql` совпадают со своей позицией, начиная с 1; ошибка называет историю и ожидаемый номер. Её вызывают тест встроенных историй (платформа, каждое `configuration/<имя>`, метабаза) и `configurationtest.Check` для миграций внешней конфигурации. Расширения (`10000+`, общая история модулей, порядок произвольный) не проверяются.
10. **Проверка переходного DDL охватывает метабазу**: `TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL` читает и `db/meta/*.sql`.
11. **Документы** — раздел «Документация».

## Что не входит
- Записи `docs/sdk/CHANGELOG.md` прошлых версий не переписываются. Новая запись — в 4.0.0 (не выпущен тегом).
- Остальные группы анализа (ключи источников курсов, мёртвый код, фронтенд, исключения архитектурных тестов, отпечатки крипто) — отдельные задачи.

## Решения
- **Где.** Механизмы платформы (`migration`, `db/`, `internal/core/version`, `internal/core/tenant`, `internal/bootstrap/tenant`, `internal/infrastructure/tenantdb`, `catalog_repo`, `internal/configuration`) и исходные миграции крипто; бизнес-правила не меняются.
- **Перенумерация, а не заглушка `00004`.** Заглушка — тот же след ради баз, которых нет. Переименование меняет номера; содержимое и порядок применения прежние, кроме удаляемых переносов данных (п. 4) и ссылок на номера в комментариях.
- **Старые базы пересоздаются — обязательно, независимо от того, что ответит goose** (N8). goose v3.27.0 не мешают записанные версии без файлов; на старой базе он либо откажет на неприменённых файлах ниже старшей применённой версии (крипто 1…4 при применённых 6…9), либо, если номера совпали, ничего не применит и покажет прежнюю старшую версию. Ни то ни другое не корректно, инструмента переноса нет по правилу стадии. Базы разработчиков, метабаза и база тенанта локального стенда создаются заново.
- **`BackfillCatalogCodes` — инструмент переноса.** Документ называет его так: «Элементы без кода из прошлых версий». Пути записи справочников: импорт XLSX идёт через сервис (`auto_import.go:327`), сид контрагентов задаёт `CP-GEN-…`, `demoseed` валют — ISO-код. Единственный обход — `CreateKeylessAccount` с явным кодом: он теперь отвергает пустой, а не полагается на повторную нумерацию.
- **Тенант без конфигурации невозможен.** Создание и так требует имя (`CreateTenantInput.Validate`), резервирование сразу его записывает. Пустое значение существовало только для записей до появления колонки — их нет. `CHECK` в метабазе делает это инвариантом хранилища.
- **Проверка непрерывности — общая функция**, а не только тест репозитория: правило касается любой конфигурации, в том числе вынесенной в свой репозиторий (`sdktest.Check` → `configurationtest.Check`).

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции трёх историй, существующие данные | Номера файлов платформы (5…10 → 4…9) и крипто (6…9 → 1…4); метабаза — один файл с итоговой `tenants`; удаляются переносы данных внутри SQL, перенос общей истории и нумерация старых справочников. Данных нет: базы пересоздаются. Расширения (`10000+`) не затрагиваются. Порядок применения: платформа → база → надстройка → расширения |
| HTTP API, контракты фронта | Форма DTO прежняя. Значение `expectedSchemaVersion` в `GET /api/v1/system/version` (`handlers/system_version.go:31`) и в разделе «Информация о системе» (`frontend/components/settings/system-info-section.tsx:241`) становится 9 (N11). `CreateKeylessAccount` не HTTP-путь |
| Формы и списки фронта | не затрагивает: код справочника присваивает `CatalogService` |
| Права: роли, FLS, RLS | не затрагивает: `SyncPermissions` прежний; проверяется, что `MigrationOptions` по-прежнему синхронизирует права (критерий 6) |
| Фильтры, поиск | не затрагивает: схема та же |
| Поиск ссылок, связанные документы | не затрагивает |
| Удаление помеченных | не затрагивает |
| Загрузка и выгрузка XLSX | не затрагивает: импорт справочника идёт через сервис и получает код серии (`auto_import.go:327`) |
| Проведение, регистры | не затрагивает: `CheckAccumulationRegisters`/`CheckInformationRegisters` остаются; номер файла общих триггеров регистров накопления `00006` → `00005` в комментариях (`trade/00002_trade_stock.sql:136`, `posting-engine.md`, `docs/trade/README.md`) |
| Хуки, outbox, автоматизации | не затрагивает |
| Отчёты | не затрагивает |
| Печатные формы | не затрагивает |
| Транзакции и конкурентная запись | `ensureHistory` — одна транзакция под advisory lock `metapus_migrations`; `Registry` обновляет схему тенанта только при совпадающей конфигурации |
| Многоарендность | `tenants.configuration` обязательна (`CHECK`); тенант не принимает чужую конфигурацию и не «присваивается» первому бинарнику; первая надстройка подключается как раньше. `schema_version` ожидает 9, `configuration_schema_version` крипто — 4 |
| `pkg/sdk` | API прежний; значение `migration.PlatformSchemaVersion` — 9; `catalog_repo.CreateKeylessAccount` отвергает пустой код; запись в CHANGELOG 4.0.0 |

## Файлы
| Файл | Что |
|---|---|
| `db/migrations/00005…00010_*.sql` | → `00004…00009` |
| `db/configuration/crypto/00006…00009_*.sql` | → `00001…00004`; ссылки на номера; без переносов данных (п. 4) |
| `db/configuration/trade/00002_trade_stock.sql` | комментарий: `00005_accumulation_registers.sql` |
| `db/meta/00001_tenants.sql` | итоговая `tenants`, строгий DDL, без ремонта |
| `db/meta/00002_tenant_configuration.sql`, `00003_tenant_addon.sql` | удалить |
| `db/assets.go`, `db/assets_test.go` | функция непрерывности и её тест |
| `internal/configuration/configurationtest/check.go` (+ тест) | вызов проверки непрерывности |
| `internal/core/version/version.go` | `ExpectedSchemaVersion = 9` |
| `internal/infrastructure/storage/postgres/migration/runner.go`, `permissions.go` | без переноса истории и нумерации справочников; `ensureHistory` |
| `…/migration/catalog_codes.go`, `catalog_codes_integration_test.go` | удалить |
| `…/migration/history_integration_test.go`, `runner_integration_test.go`, `crypto_contract_test.go` | см. критерии; имена файлов крипто и метабазы |
| `internal/core/tenant/{provisioning,types}.go`, `internal/bootstrap/tenant/tenant.go` (+ тесты), `internal/infrastructure/tenantdb/registry.go` | без приёма пустой конфигурации |
| `internal/infrastructure/storage/postgres/tenant_provisioning_integration_test.go` | `METAPUS_TEST_ADMIN_DSN`; без «принятия»; отказ метабазы на пустую конфигурацию; правдоподобная версия конфигурации |
| `internal/infrastructure/storage/postgres/catalog_repo/integration_lookup.go` (+ интеграционный тест) | `CreateKeylessAccount` отвергает пустой код |
| `internal/infrastructure/storage/postgres/testsupport/security.go`, `integration_repo/runtime_integration_test.go`, `crypto_integration_repo/fixture_integration_test.go` | `METAPUS_TEST_ADMIN_DSN` |
| `internal/configuration/crypto/domain/crypto/cryptointegrations/catalog_test.go` | имя файла крипто |
| `internal/configuration/{migrations,configuration}.go`, `stack_test.go` | без `WithCatalogCodes`/`CatalogDefinitions` |
| `cmd/integration-test/main.go`, `main_test.go` | одно имя DSN кластера |
| `.agents/consensus/bin/gates`, `.agents/skills/metapus-architecture/references/patterns.md` | (Lead) |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | Свежая база получает платформу `1…9` и крипто `1…4` без пропусков | `./internal/infrastructure/storage/postgres/migration` · `TestFreshSchemaHasNoLegacySettlementRegister` (или переименованный `TestFreshSchemaAppliesEveryMigrationInOrder`) на `scratchDatabase` | после `Run(withCrypto)` история платформы `[0,1,…,9]`, история крипто `[0,1,2,3,4]`; `Schema.Version == 9`, `Schema.ConfigurationVersion == 4` — литералами, не через `HighestVersion` (N6) |
| 2 | Нумерация каждой истории непрерывна | `./db` · `TestMigrationHistoriesAreNumberedWithoutGaps` | встроенные платформа, все `configuration/<имя>`, метабаза проходят; на `fstest.MapFS` проходит `1,2,3` и падают `1,3`, `1,3,3` (два файла версии 3), `2,3`; ошибка называет историю и ожидаемый номер |
| 3 | Внешняя конфигурация с пропуском в миграциях отвергается | `./internal/configuration/configurationtest` · тест `Check` | конфигурация с миграциями `1,3` даёт ошибку `Check`, с `1,2` — нет |
| 4 | `ExpectedSchemaVersion` совпадает со старшей миграцией | `./internal/core/version` · `TestExpectedSchemaVersionMatchesPlatformMigrations` | динамическое равенство с `HighestVersion` (как сейчас) |
| 5 | Конфигурация или надстройка без миграций помечает базу пустой историей, повторно и под блокировкой | `./internal/infrastructure/storage/postgres/migration` · `TestRunMarksAConfigurationWithoutMigrations` (новый, N9) | дважды `Run(WithConfiguration("none", nil))`: история `goose_db_version_none` ровно `[0]`; затем `Run(withCrypto)` → `ErrConfigurationMismatch`; то же для надстройки без файлов (`WithConfiguration(<база>, src)`, `WithAddOn("x", nil)`) — история `[0]` |
| 6 | Миграция не нумерует справочники, но прежние опции работают | `./internal/configuration` · тест `MigrationOptions` с наблюдаемым эффектом (N7): `Run` с `configuration.MigrationOptions` конфигурации с правом и декларативным регистром создаёт право и проходит проверку регистра (интеграционный, если нужна база) | права синхронизированы, регистр проверен; символов `WithCatalogCodes`, `BackfillCatalogCodes`, `CatalogDefinitions`, `options.catalogs` нет в действующем коде и документах (кроме CHANGELOG прошлых версий и архивов `.agents/consensus`) |
| 7 | `CreateKeylessAccount` не создаёт элемент без кода | `./internal/infrastructure/storage/postgres/catalog_repo` · интеграционный тест keyless-аккаунта | `""` и `"  "` → ошибка, строки с переданным ID нет; явный код сохраняется как передан |
| 8 | Тенант без конфигурации невозможен, смена конфигурации отвергается, первая надстройка подключается | `./internal/infrastructure/storage/postgres` · `TestTenantProvisioningPostgres`; `./internal/bootstrap/tenant` · тест `belongsTo`; `./internal/core/tenant` · тест `Provisioner` | `INSERT`/`UPDATE tenants SET configuration = ''` отвергает `CHECK`; `Provision` другой конфигурации → `ErrConfigurationMismatch`; `UpdateSchema` с другой конфигурацией не меняет строку; тенант базы без надстройки принимает надстройку своей базы |
| 9 | Метабаза создаётся одной миграцией и повторный `RunMeta` ничего не делает | `./internal/infrastructure/storage/postgres` · тест `RunMeta` на свежей базе (новый или в составе провижининга) | история метабазы `[0,1]`; повторный `RunMeta` без применений; провижининг тенанта проходит |
| 10 | Переходного DDL нет ни в одной истории, включая метабазу | `./internal/infrastructure/storage/postgres/migration` · `TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL` | файлы `db/meta` входят в проверку; на текущих файлах зелёный |
| 11 | Тестовый кластер называется одной переменной | `./cmd/integration-test` · `TestIntegrationEnvironmentCannotReuseInputDatabase` и соседние | дочернему `go test` передаётся `METAPUS_TEST_ADMIN_DSN`; `TENANT_POSTGRES_TEST_URL` и `METAPUS_TEST_INTEGRATIONS_DSN` нет в действующем коде и документах |
| 12 | Тесты, которые сами поднимают базы, проходят на перенумерованных миграциях с одним DSN кластера | gates, файл `integration` (N2): `TestTenantProvisioningPostgres`, `TestCustodyWithdrawalNeverBorrowsAndKeepsForeignReservation`, `TestDepositRotationAtomicReplayAndPermanentAttribution`, по одному именованному тесту `integration_repo` и `crypto_integration_repo`, `./configurations/trade/...`, `./configurations/automotive/...` | каждая строка проходит хотя бы один тест; Sol называет в отчёте выбранные тесты `integration_repo`/`crypto_integration_repo` |
| 13 | Содержимое переименованных миграций не изменилось, кроме перечисленного | ревью Lead: `git diff -M HEAD -- db/` | у каждой пары «старый → новый файл» различия — только ссылки на номера в комментариях и удалённые переносы данных (п. 4); Sol перечисляет различия в отчёте |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/... ./db/... ./internal/core/... ./internal/configuration/... ./internal/bootstrap/tenant/... ./cmd/integration-test/...
golangci-lint run ./...
go run ./cmd/http-contracts -check
```

Интеграционные — файл `integration` задачи (их запускают gates).

## Документация
- `db/migrations/README.md`: без абзацев «Перенос старой истории» и о пропуске версии 4; таблица файлов с новыми номерами; история надстройки (`goose_db_version_<надстройка>`, `addon_schema_version`) и порядок «платформа → база → надстройка → расширения» (N11); «версии идут от `00001`» без оговорки про крипто; «список провайдеров интеграций в `00001`» крипто; в описании `migration.Run` нет синхронизации кодов справочников.
- `docs/systems/numerator.md`: без абзаца «Элементы без кода из прошлых версий».
- `docs/systems/configuration-layers.md:51`: история платформы — `goose_db_version_platform`; метабаза — одна миграция.
- `docs/operations/public-nile-deployment.md:~401`: сверять обе именованные истории тенанта (`goose_db_version_platform`, `goose_db_version_crypto`) с версиями бинарника (без числа `76`); при этом обновлении метабаза и база тенанта стенда пересоздаются (N8).
- Ссылки на файлы и голые номера миграций (N11): `docs/METADATA.md` (ссылку регистра курсов направить на платформенную миграцию, создающую таблицу), `docs/systems/{settings-system,document-sequences,document-statuses,exchange-rates-design,posting-engine}.md`, `docs/trade/README.md`, `docs/reference/document-register-matrix.md`, `docs/crypto/*`, `docs/operations/{integration-accounts,crypto-deposit-address-rotation}.md`, `docs/howto/{add-blockchain-network,add-rpc-provider}.md`. Поиск — и по `0000N_`, и по голым `00005`…`00010` в документах, Go и SQL.
- `docs/sdk/CHANGELOG.md` 4.0.0: перенумерация без пропуска, `ExpectedSchemaVersion` = 9; удалены перенос общей истории goose, нумерация справочников при миграции, приём тенанта без конфигурации; `CreateKeylessAccount` отвергает пустой код; `configurationtest.Check` проверяет непрерывность; тестовый кластер — только `METAPUS_TEST_ADMIN_DSN`.
