# 006 — ревью, цикл 1

Gates: зелёные (`gates-r1.log`) · Интеграционные: 224 PASS в 9 строках, FAIL/SKIP нет · Покрытие: `coverage-r1.txt` (7 строк, защитные ветки) · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Astra: `astra-review-1.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestFreshSchemaHasNoLegacySettlementRegister` | да |
| 2 | `TestMigrationHistoriesAreNumberedWithoutGaps` | да |
| 3 | `TestCheckExternalMigrationVersions` | да |
| 4 | `TestExpectedSchemaVersionMatchesPlatformMigrations` | да |
| 5 | `TestRunMarksAConfigurationWithoutMigrations` | частично: ожидание блокировки и последовательный отказ доказаны, гонка двух первых надстроек — нет (A-N2) |
| 6 | `TestMigrationOptionsSyncPermissionsAndCheckRegisters` | да |
| 7 | `TestCreateKeylessAccountRequiresExplicitCode` | да |
| 8 | `TestTenantProvisioningPostgres`, `TestBelongsTo`, `TestProvisionerRefusesATenantOfAnotherConfiguration` | да |
| 9 | `TestTenantProvisioningPostgres` | да |
| 10 | `TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL` | частично: метабаза в обходе, но `ALTER TABLE … ADD CONSTRAINT … CHECK` и `ALTER` с отступом проходят (A-N5) |
| 11 | тесты `cmd/integration-test` | да |
| 12 | строки integration | да |
| 13 | сверка пар (Astra сверила все 10 с `6fdaff16`) | да для пар; но п. 4 спецификации пропустил два мёртвых переноса (A-N1) |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| A-N1 | astra | major | executor_error | `db/configuration/crypto/00001_crypto_core.sql:2664` | `INSERT … SELECT` политик пула и сети вставляют 0 строк: Sepolia добавляется на 2676, политики создают триггеры `AFTER INSERT` (2498, 2554); тест требует текст мёртвого оператора | принято: проверено чтением — функции `initialize_crypto_*_policy` и триггеры на `cat_blockchain_networks` объявлены раньше |
| A-N2 | astra | major | pre_existing | `migration/runner.go:112` | `refuseOtherConfigurations` вне блокировки: два параллельных `Run` с разными первыми надстройками оставляют обе истории | принято: одна сессионная блокировка на весь `Run` |
| A-N3 | astra | minor | pre_existing | `db/configuration/crypto/00002_crypto_outbound.sql:2279` | сид создаёт iTRX-аккаунт для каждой сети, на свежей базе — для EVM Sepolia, хотя iTRX — TRON | принято: аккаунт заводит оператор через UI (`public-nile-deployment.md:130`); код и тесты на сид не опираются |
| A-N4 | astra | major→minor | pre_existing | `docs/operations/crypto-aml-testnet-emulator.md:22` | «миграции до 75» и номера 00061–00073 в четырёх документах AML | принято как minor (документация, не поведение) |
| A-N5 | astra | minor | tooling_gap | `migration/crypto_contract_test.go:218` | проверка переходного DDL пропускает `ALTER … ADD CONSTRAINT … CHECK` в метабазе и `ALTER` с отступом | принято |
| A-N6 | astra | minor | tooling_gap | `.agents/consensus/bin/gates:68` | тесты получают `METAPUS_TEST_ADMIN_DSN` извне, а базу gates создают в фиксированном контейнере | принято, исправляет Lead: gates всегда работают с одноразовым кластером `metapus-it-pg` (локального `psql` нет), внешний DSN не подхватывается |
| L1 | lead | minor | executor_error | `db/meta/00001_tenants.sql` | у `addon` нет `CHECK`, хотя у `configuration` есть | принято |
| L2 | lead | nit | tooling_gap | `$T/integration` | потребители `ExchangeRateDSN` не запускаются в gates | принято, исправляет Lead: строка `TestExchangeRateHistoryVersionsAndFencing` |

## Итог
На доработку: A-N1, A-N2, A-N3, A-N4, A-N5, L1 · Lead: A-N6, L2 · Статус: rework
