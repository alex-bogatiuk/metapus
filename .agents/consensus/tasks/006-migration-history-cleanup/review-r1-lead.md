# 006 — ревью Lead, цикл 1 (до чтения Astra)

Прочитано: diff `runner.go`, `db/assets.go`, `configurationtest/check.go`, `tenant/{provisioning,types,registry}.go`, `bootstrap/tenant/tenant.go`, `tenantdb/registry.go`, `catalog_repo/integration_lookup.go`, `testsupport/{security,exchange_rates}.go`; `db/meta/00001_tenants.sql`; тесты `TestMigrationHistoriesAreNumberedWithoutGaps`, `TestRunMarksAConfigurationWithoutMigrations`. `grep` по действующему коду и документам: ни старых имён DSN (`TENANT_POSTGRES_TEST_URL`, `METAPUS_TEST_INTEGRATIONS_DSN`, `METAPUS_TEST_EXCHANGE_RATES_DSN`), ни удалённых символов, ни старых номеров файлов. Gates r1 зелёные, интеграционные — 224 PASS в 9 строках, FAIL/SKIP нет.

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestFreshSchemaHasNoLegacySettlementRegister` | да (литералы историй по отчёту Sol, строка 1 integration) |
| 2 | `TestMigrationHistoriesAreNumberedWithoutGaps` | да: встроенные истории, включая метабазу; `1,3`, `1,3,3`, `1,2,2`, `2,3` |
| 3 | `TestCheckExternalMigrationVersions` | да |
| 4 | `TestExpectedSchemaVersionMatchesPlatformMigrations` | да (unit-extra) |
| 5 | `TestRunMarksAConfigurationWithoutMigrations` | да, и сильнее требуемого: проверяет, что история создаётся только под advisory lock |
| 6 | `TestMigrationOptionsSyncPermissionsAndCheckRegisters` | да (последняя строка integration) |
| 7 | `TestCreateKeylessAccountRequiresExplicitCode` | да |
| 8 | `TestTenantProvisioningPostgres`, `TestBelongsTo`, `TestProvisionerRefusesATenantOfAnotherConfiguration` | да |
| 9 | `TestTenantProvisioningPostgres` | да |
| 10 | `TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL` | да |
| 11 | тесты `cmd/integration-test` | да |
| 12 | строки integration | да |
| 13 | сверка пар | отчёт Sol: 7 пар побайтно, 3 — удалённые переносы и две ссылки `00009`→`00004`; проверю `git diff -M` после staging |

## Отступление Sol
Нашёл четвёртое имя DSN кластера (`METAPUS_TEST_EXCHANGE_RATES_DSN`) и перевёл его фикстуру на `METAPUS_TEST_ADMIN_DSN` — в духе спецификации, принимаю.

## Покрытие
7 строк без покрытия: защитные ветки `CheckContiguousVersions` (nil-источник, ошибка чтения), ошибка `CreateVersionTable`, `ExchangeRateDSN` (тесты курсов не входят в integration задачи; Sol прогонял их отдельно).

## Замечания
- L1 (minor): в метабазе `configuration` закреплена `CHECK`, а `addon` — нет: ни формата имени, ни `addon <> configuration`, хотя `CreateTenantInput.Validate` требует оба. Инвариант хранилища должен быть одинаковым для обеих колонок: `CHECK (addon = '' OR addon ~ '^[a-z][a-z0-9_]{0,39}$' AND addon <> configuration)`.
- L2 (nit, tooling_gap): `ExchangeRateDSN` поменялся, но ни одна строка integration не запускает его потребителей — добавить именованный тест курсов.
