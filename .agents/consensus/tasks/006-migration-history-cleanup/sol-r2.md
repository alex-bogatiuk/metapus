## Сделано

Исправлены все шесть замечаний цикла 1. Все 10 строк `integration` прошли на отдельном PostgreSQL 17.

| Замечание | Изменение | Проверка |
|---|---|---|
| A-N1 | Из `00001_crypto_core.sql` удалены оба пустых `INSERT … SELECT` политик. Из `TestWalletPoolMigrationUsesDurableCursorAndBudgetGate` удалена проверка текста `SELECT id, FALSE`. | `TestFreshSchemaCreatesDisabledPoliciesForEveryNetwork` подтверждает ровно по одной выключенной политике каждого вида для Sepolia и для сети, добавленной после миграции. |
| A-N2 | `migration.Run` берёт сессионную блокировку до проверки историй и освобождает её в `defer`. Goose и остальные шаги используют то же физическое соединение. При потере соединения запуск завершается ошибкой. `ensureHistory` атомарно создаёт таблицу и версию `0` под блокировкой runner. | `TestRunRefusesASecondAddOnInstalledConcurrently` ставит оба запуска в очередь. Один проходит, второй получает `ErrConfigurationMismatch`. В базе остаётся только история победителя. Тест прошёл 10 раз под `-race`. |
| A-N3 | Из `00002_crypto_outbound.sql` удалён seed iTRX. Аккаунт создаёт оператор через UI. [Инструкция для Nile](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/operations/public-nile-deployment.md:130) | `TestRunAllFreshCryptoLifecycleSchema` подтверждает, что после миграции iTRX-аккаунтов нет. |
| A-N4 | В пяти руководствах заменены старые номера миграций крипто. В руководстве по AML inventory удалено устаревшее утверждение о заполнении очереди при миграции. | Поиск по `docs/` не нашёл старых номеров, относящихся к миграциям крипто. Ссылки на SQL проверены. |
| A-N5 | Разбор строки вынесен из обхода файлов. Проверка `ALTER TABLE` учитывает любой регистр и начальные пробелы. В Up метабазы запрещён любой `ALTER TABLE`. | `TestTransitionalDDLChecksAlterTableAcrossHistories` отклоняет оба примера из ревью и пропускает `UPDATE` и `DROP` с отступом в теле PL/pgSQL. Проверка действующих миграций прошла. |
| L1 | В `db/meta/00001_tenants.sql` добавлен `chk_tenants_addon`. | `TestTenantProvisioningPostgres` подтверждает отказ для неверного имени, имени длиннее 40 символов и имени, равного базе. Тот же тест принимает пустое значение и подключает надстройку с допустимым именем. |

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка и результат |
|---|---|---|
| 1 | `migration` · `TestFreshSchemaHasNoLegacySettlementRegister` | **Прошёл.** Истории новой базы `[0…9]` и `[0…4]`, версии схемы `9` и `4`. |
| 2 | `./db` · `TestMigrationHistoriesAreNumberedWithoutGaps` | **Прошёл.** Встроенные истории непрерывны. Проверены пропуск, дубликат и отсутствие первой версии. |
| 3 | `configurationtest` · `TestCheckExternalMigrationVersions` | **Прошёл.** `Check` принимает `1,2` и отклоняет `1,3` с ожиданием `00002`. |
| 4 | `./internal/core/version` · `TestExpectedSchemaVersionMatchesPlatformMigrations` | **Прошёл.** Константа совпадает со старшей платформенной миграцией. |
| 5 | `migration` · `TestRunMarksAConfigurationWithoutMigrations`, `TestRunRefusesASecondAddOnInstalledConcurrently` | **Прошли.** Для базы и надстройки без SQL `Run` ждёт блокировку, создаёт историю `[0]` и оставляет её такой при повторе. Чужой слой отклоняется. При гонке двух надстроек в базе остаётся история одной. |
| 6 | `./internal/configuration` · `TestMigrationOptionsSyncPermissionsAndCheckRegisters` | **Прошёл.** Право создано и выдано `admin`. Сверка декларативного регистра проходит до удаления колонки и возвращает ошибку после него. Удалённые символы нумерации отсутствуют. |
| 7 | `catalog_repo` · `TestCreateKeylessAccountRequiresExplicitCode` | **Прошёл.** Пустой и пробельный коды отклоняются без вставки. Явный код сохраняется дословно. |
| 8 | `postgres` · `TestTenantProvisioningPostgres`<br>`./internal/bootstrap/tenant` · `TestBelongsTo`<br>`./internal/core/tenant` · `TestProvisionerRefusesATenantOfAnotherConfiguration` | **Прошли.** Пустая конфигурация отклоняется при `INSERT` и `UPDATE`. Чужая конфигурация отклоняется, строка после неудачного `UpdateSchema` совпадает с исходной. Ограничение `addon` проверено, первая допустимая надстройка подключается. |
| 9 | `postgres` · `TestTenantProvisioningPostgres` | **Прошёл.** История метабазы `[0,1]`, повторный `RunMeta` ничего не применяет, тенант становится `active`. |
| 10 | `migration` · `TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL`, `TestTransitionalDDLChecksAlterTableAcrossHistories` | **Прошли.** Проверены все встроенные истории. Метабаза отклоняет `ALTER TABLE … ADD CONSTRAINT … CHECK`, любая история отклоняет `alter table … add column` с отступом. |
| 11 | `./cmd/integration-test` · `TestIntegrationEnvironmentCannotReuseInputDatabase`, `TestIntegrationRunnerRequiresExplicitCluster` | **Прошли.** Дочерний процесс получает `METAPUS_TEST_ADMIN_DSN` и отдельные DSN рабочих баз. Старые имена отсутствуют в действующем коде и документации. |
| 12 | Все строки `integration`, включая `integration_repo` · `TestIntegrationAccountsPersistQuotaAndConcurrentSelection`, `crypto_integration_repo` · `TestDRPCImportRequiresExpiryAndCannotRenewExistingPeriod`, `register_repo` · `TestExchangeRateHistoryVersionsAndFencing` | **10 из 10.** В каждой строке прошёл хотя бы один тест. Тест курсов прошёл с `METAPUS_TEST_ADMIN_DSN`. |
| 13 | Ручная сверка каждой пары с `HEAD` | **Подтверждено.** Семь файлов совпадают побайтно. Различия в трёх оставшихся файлах соответствуют спецификации и замечаниям A-N1 и A-N3. |

## `INSERT … SELECT` в Up

После двух циклов из 27 операторов осталось 20. Сохранены девять операторов seed прав платформы, десять операторов seed прав крипто и заполнение `cat_items__automotive` при установке надстройки. Удалены перенос reorg-компенсаций, три дозаполнения AML, два пустых оператора политик и seed iTRX. Операторы внутри функций и триггеров сохранены.

## Сверка переименований

| Старый файл → новый файл | Различия |
|---|---|
| `00005_platform.sql` → `00004_platform.sql` | Побайтное совпадение. |
| `00006_accumulation_registers.sql` → `00005_accumulation_registers.sql` | Побайтное совпадение. |
| `00007_period_lock.sql` → `00006_period_lock.sql` | Побайтное совпадение. |
| `00008_document_status_history.sql` → `00007_document_status_history.sql` | Побайтное совпадение. |
| `00009_sequence_boundaries.sql` → `00008_sequence_boundaries.sql` | Побайтное совпадение. |
| `00010_idempotency_archive_index.sql` → `00009_idempotency_archive_index.sql` | Побайтное совпадение. |
| `00006_crypto_core.sql` → `00001_crypto_core.sql` | Удалены перенос reorg-компенсаций и два пустых оператора политик. |
| `00007_crypto_outbound.sql` → `00002_crypto_outbound.sql` | Удалён seed iTRX. В двух комментариях номер custody изменён с `00009` на `00004`. |
| `00008_crypto_aml.sql` → `00003_crypto_aml.sql` | Удалены три дозаполнения AML. |
| `00009_crypto_custody.sql` → `00004_crypto_custody.sql` | Побайтное совпадение. |

## Проверки

- `go build ./...`, `go vet ./...`, `go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/... ./db/... ./internal/core/... ./internal/configuration/... ./internal/bootstrap/tenant/... ./cmd/integration-test/...` — прошёл. Отдельно прошли тесты DDL пакета `migration`.
- `golangci-lint run ./...` — 0 замечаний. `go run ./cmd/http-contracts -check` — контракты всех четырёх конфигураций совпали.
- Все 10 строк `integration` — прошли. Дополнительно прошли 10 повторов гонки надстроек под `-race`, проверки отката AML, тесты маркеров и расширенная выборка тестов курсов.
- SQL метабазы прошёл `Up → Down → Up`. После повторного Up в схеме есть `chk_tenants_addon`.

## Отступления

- Отступлений от шести замечаний нет. Команды из `integration` запущены напрямую, поскольку `gates` записывает отчёты в `.agents/`.

## Вопросы к архитекторам

- Нет.