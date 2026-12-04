# 006 — ревью Lead, цикл 2 (до чтения Astra)

Прочитано: `diff-r2-delta.patch` целиком (15 файлов), `runner.go` (`Run`, `openTenantDB`, `lockTenantMigrations`, `ensureHistory`), отчёт `sol-r2.md`. Gates r2 зелёные, интеграционные — 235 PASS в 10 строках, FAIL/SKIP нет.

## Замечания цикла 1
| # | Исправлено? | Чем доказано |
|---|---|---|
| A-N1 | да: оба оператора удалены, текстовая проверка снята | `TestFreshSchemaCreatesDisabledPoliciesForEveryNetwork`: Sepolia и сеть, вставленная после миграции, — по одной выключенной политике каждого вида |
| A-N2 | да: сессионная блокировка на весь `Run`; пул из одного соединения, `BeforeConnect` запрещает второе физическое соединение, поэтому потеря сессии — ошибка, а не тихая потеря блокировки | `TestRunRefusesASecondAddOnInstalledConcurrently`: оба `Run` ждут блокировку, которую держит тест; при старом коде оба прошли бы проверку историй до неё — тест ловит исходную ошибку |
| A-N3 | да | `TestRunAllFreshCryptoLifecycleSchema`: iTRX-аккаунтов нет |
| A-N4 | да: пять документов + `crypto-aml-inventory-allocations.md` (устаревшее «миграция заполняет очередь») | чтение дельты |
| A-N5 | да: `isTransitionalDDL` нормализует пробелы и регистр, в метабазе запрещён любой `ALTER TABLE` | `TestTransitionalDDLChecksAlterTableAcrossHistories`, 7 случаев, включая оба примера Astra |
| L1 | да: `chk_tenants_addon` | `TestTenantProvisioningPostgres` |

## Покрытие
12 строк без покрытия — защитные ветки: ошибка `pg_advisory_unlock`, ошибки `Conn`/`ExecContext` блокировки, ошибка разбора DSN и повторного соединения в `openTenantDB`, ошибки `CreateVersionTable`/`Insert`, nil-источник и ошибка чтения в `CheckContiguousVersions`.

## Новые замечания
Нет.
