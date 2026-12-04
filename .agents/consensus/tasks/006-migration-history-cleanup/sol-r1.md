## Сделано

- В `db/migrations` и `db/configuration/crypto` платформенные миграции идут от `00001` до `00009`, крипто — от `00001` до `00004`. Проверка непрерывности в `db/assets.go` также используется в `configurationtest.Check`.
- В `db/meta/00001_tenants.sql` собрана итоговая схема метабазы. `Provisioner`, CLI тенантов и реестр требуют совпадения конфигурации и поддерживают подключение первой надстройки.
- Из `migration.Run` удалены перенос общей истории goose и нумерация старых справочников. Пустая именная история создаётся через `goose.Store` под advisory lock. `CreateKeylessAccount` отклоняет пустой и пробельный код.
- Runner и фикстуры используют `METAPUS_TEST_ADMIN_DSN` для подключения к тестовому кластеру. Обновлены ссылки на миграции, порядок пересоздания баз и запись SDK 4.0.0. [README миграций](/Users/alexandrbogatiuk/GolandProjects/metapus/db/migrations/README.md), [CHANGELOG SDK](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/sdk/CHANGELOG.md)

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Ключевая проверка и результат |
|---|---|---|---|
| 1 | Свежая схема платформы и крипто | `migration` · `TestFreshSchemaHasNoLegacySettlementRegister` | **Прошёл.** После `Run(withCrypto)` истории равны `[0…9]` и `[0…4]`, версии схемы равны литералам `9` и `4`. |
| 2 | Непрерывная нумерация | `./db` · `TestMigrationHistoriesAreNumberedWithoutGaps` | **Прошёл.** Проверены платформа, метабаза и все встроенные конфигурации. `1,2,3` проходит. `1,3`, `1,3,3`, `1,2,2` и `2,3` отклоняются с именем истории и ожидаемым номером. |
| 3 | Контракт внешней конфигурации | `configurationtest` · `TestCheckExternalMigrationVersions` | **Прошёл.** Вызов `Check` принимает `1,2` и отклоняет `1,3` с ожиданием `00002`. |
| 4 | Ожидаемая версия платформы | `./internal/core/version` · `TestExpectedSchemaVersionMatchesPlatformMigrations` | **Прошёл.** Константа совпадает со старшей встроенной миграцией. |
| 5 | Пустые именные истории | `migration` · `TestRunMarksAConfigurationWithoutMigrations/{configuration,add-on}` | **Прошли оба случая.** `Run` ждёт advisory lock. После его освобождения и после повторного запуска в истории ровно `[0]`. Попытка применить чужую конфигурацию или надстройку возвращает `ErrConfigurationMismatch`. |
| 6 | Опции миграции | `./internal/configuration` · `TestMigrationOptionsSyncPermissionsAndCheckRegisters` | **Прошёл.** Право создано и выдано роли `admin`. Схема декларативного регистра проходит сверку, а удаление колонки приводит к ошибке следующего `Run`. Поиск подтвердил удаление символов нумерации из действующего кода и документации. |
| 7 | Код keyless-аккаунта | `catalog_repo` · `TestCreateKeylessAccountRequiresExplicitCode` | **Прошёл.** `""` и `"  "` возвращают ошибку валидации, строки с переданными ID отсутствуют. Явный код, включая крайние пробелы, сохранён дословно. |
| 8 | Конфигурация и первая надстройка тенанта | `postgres` · `TestTenantProvisioningPostgres`<br>`./internal/bootstrap/tenant` · `TestBelongsTo`<br>`./internal/core/tenant` · `TestProvisionerRefusesATenantOfAnotherConfiguration` | **Прошли.** `INSERT` и `UPDATE` с пустой конфигурацией отклоняет `CHECK`. Чужую конфигурацию отклоняют CLI, `Provision` и `UpdateSchema`. После неудачного `UpdateSchema` строка совпадает с исходной. Первая надстройка своей базы применяется и записывается. |
| 9 | Метабаза из одной миграции | `postgres` · `TestTenantProvisioningPostgres` | **Прошёл.** История равна `[0,1]`, повторный `RunMeta` ничего не применяет, провижининг переводит тенанта в `active`. |
| 10 | Итоговый DDL | `migration` · `TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL` | **Прошёл.** Проверены Up платформы, конфигураций, расширений и метабазы. |
| 11 | Единый DSN кластера | `./cmd/integration-test` · `TestIntegrationEnvironmentCannotReuseInputDatabase`, `TestIntegrationRunnerRequiresExplicitCluster` | **Прошли.** Дочерний процесс получает один `METAPUS_TEST_ADMIN_DSN` и отдельные DSN рабочих баз. Старые имена отсутствуют в действующем коде и документации. |
| 12 | Интеграции после перенумерации | `postgres` · `TestTenantProvisioningPostgres`<br>`crypto_worker` · `TestCustodyWithdrawalNeverBorrowsAndKeepsForeignReservation`<br>`crypto_catalog_repo` · `TestDepositRotationAtomicReplayAndPermanentAttribution`<br>`integration_repo` · `TestIntegrationAccountsPersistQuotaAndConcurrentSelection`<br>`crypto_integration_repo` · `TestDRPCImportRequiresExpiryAndCannotRenewExistingPeriod`<br>`./configurations/trade/...`, `./configurations/automotive/...` | **Прошли все 8 строк `integration`.** В каждой строке выполнен хотя бы один тест. |
| 13 | Содержимое переименованных SQL | Ручная сверка каждой пары с `HEAD` | **Подтверждено.** Семь файлов побайтно совпадают. В трёх оставшихся различия перечислены ниже. |

## `INSERT … SELECT` в Up

Номера строк относятся к исходным файлам. Проверены 27 операторов, исполняемых при применении Up.

| Исходный файл и строки | Что записывается | Решение |
|---|---|---|
| `00002_auth.sql:356` | `auth_permissions` из `VALUES` | Оставлен seed прав интеграций. |
| `00002_auth.sql:332,337,344,351,361,385,391,404` | `auth_role_permissions` из `auth_permissions`, в том числе с `auth_roles` | Оставлены выдачи исходных прав платформы. |
| `00006_crypto_core.sql:2664,2672` | `sys_crypto_wallet_pool_policies` и `sys_crypto_network_policies` из `cat_blockchain_networks` | Оставлен seed политик сетей. |
| `00006_crypto_core.sql:2695` | `reg_crypto_reorg_compensations` из `reg_crypto_security_incidents` | Удалён перенос старых reorg-инцидентов. |
| `00006_crypto_core.sql:2712` | `auth_permissions` из `VALUES` | Оставлен seed прав RPC. |
| `00006_crypto_core.sql:2714,2721,2739,2749,2761,2772,2783,2792,2811` | `auth_role_permissions` из `auth_permissions`, в том числе с `auth_roles` | Оставлены выдачи исходных прав крипто. |
| `00007_crypto_outbound.sql:2279` | `cat_crypto_provider_accounts` из `cat_blockchain_networks` и `cat_tokens` | Оставлен seed аккаунтов iTRX. |
| `00008_crypto_aml.sql:3095` | `reg_crypto_aml_inventory_positions` из `reg_crypto_aml_wallet_baselines` | Удалено дозаполнение из существующих baseline. |
| `00008_crypto_aml.sql:3098` | `reg_crypto_aml_inventory_queue` из `doc_crypto_payments` и `sys_crypto_aml_routing_scopes` | Удалено дозаполнение из существующих платежей. |
| `00008_crypto_aml.sql:3101` | `reg_crypto_aml_resource_positions` из `reg_crypto_aml_wallet_baselines` и `cat_tokens` | Удалено дополнительно найденное дозаполнение ресурсных позиций. |
| `00001_automotive_items.sql:22` | `cat_items__automotive` из `cat_items` | Оставлено заполнение при установке надстройки на действующую базу. |

Также сохранены 13 операторов внутри функций и триггеров. Они рассчитывают остатки и обновляют AML-проекции и очереди во время работы приложения.

## Сверка переименований

| Старый файл → новый файл | Различия |
|---|---|
| `00005_platform.sql` → `00004_platform.sql` | Побайтное совпадение. |
| `00006_accumulation_registers.sql` → `00005_accumulation_registers.sql` | Побайтное совпадение. |
| `00007_period_lock.sql` → `00006_period_lock.sql` | Побайтное совпадение. |
| `00008_document_status_history.sql` → `00007_document_status_history.sql` | Побайтное совпадение. |
| `00009_sequence_boundaries.sql` → `00008_sequence_boundaries.sql` | Побайтное совпадение. |
| `00010_idempotency_archive_index.sql` → `00009_idempotency_archive_index.sql` | Побайтное совпадение. |
| `00006_crypto_core.sql` → `00001_crypto_core.sql` | Удалён перенос reorg-компенсаций вместе с его комментарием. |
| `00007_crypto_outbound.sql` → `00002_crypto_outbound.sql` | В двух комментариях ссылка на custody изменена с `00009` на `00004`. |
| `00008_crypto_aml.sql` → `00003_crypto_aml.sql` | Удалён блок из трёх дозаполнений AML. |
| `00009_crypto_custody.sql` → `00004_crypto_custody.sql` | Побайтное совпадение. |

## Проверки

- `go build ./...`, `go vet ./...`, `go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/... ./db/... ./internal/core/... ./internal/configuration/... ./internal/bootstrap/tenant/... ./cmd/integration-test/...` — прошёл.
- `golangci-lint run ./...` — 0 замечаний. `go run ./cmd/http-contracts -check` — контракты всех четырёх конфигураций совпали.
- Все строки `integration` на отдельном PostgreSQL 17 — 8 из 8. Дополнительно прошли тест `MigrationOptions`, три теста защиты от отката AML, три теста маркеров и шесть тестов курсов.
- SQL метабазы прошёл цикл `Up → Down → Up`. Ссылки на миграции в действующей документации проверены.

## Отступления

- `.git` доступен только для чтения. Файлы переименованы в рабочем дереве, содержимое каждой пары сверено напрямую с `HEAD`.
- Пункт 8 перечислял ещё два DSN как рабочие по месту передачи в runner, но фикстуры маркеров и курсов использовали их для `CREATE DATABASE`. Обе переведены на `METAPUS_TEST_ADMIN_DSN`, их тесты прошли.

## Вопросы к архитекторам

- Вопросов нет. Для Lead остаётся обновить номер SQL и убрать `WithCatalogCodes` в `patterns.md`, а также добавить `-run ^TestMigrationOptionsSyncPermissionsAndCheckRegisters$ ./internal/configuration` в файл `integration`, чтобы gates запускали тест критерия 6.