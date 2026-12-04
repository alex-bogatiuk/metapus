Ревью цикла 1 задачи `.agents/consensus/tasks/006-migration-history-cleanup/spec.md` приняло шесть замечаний. Сводка — `.agents/consensus/tasks/006-migration-history-cleanup/review-r1.md`. Исправь их в рабочем дереве (оно содержит твою реализацию цикла 1) и закончи отчётом в том же формате, что `sol-r1.md`: матрица критериев и что изменилось по каждому замечанию. Стадия MVP: без слоёв совместимости, `.agents/` не трогай.

1. **A-N1 (major).** В `db/configuration/crypto/00001_crypto_core.sql` (около строки 2664) два `INSERT … SELECT` в `sys_crypto_wallet_pool_policies` и `sys_crypto_network_policies` всегда вставляют ноль строк. Сети в `cat_blockchain_networks` к этому моменту нет, Sepolia добавляется ниже. Политики каждой сети уже создают триггеры `AFTER INSERT` на `cat_blockchain_networks` (`initialize_crypto_wallet_pool_policy`, `initialize_crypto_network_policy`).
   - Удали оба оператора.
   - В `TestWalletPoolMigrationUsesDurableCursorAndBudgetGate` (`migration/crypto_contract_test.go`) убери требование текста `SELECT id, FALSE`.
   - Вместо него докажи результат интеграционным тестом на свежей базе. У Sepolia после миграции ровно одна политика каждого вида, пул выключен (`enabled = FALSE`). То же верно для сети, вставленной после миграции.
   - Имя теста должно совпадать с шаблоном `^Test(RunAll|FreshSchema|RunRefuses|RunMarks|PlatformPermission)`, например `TestFreshSchemaCreatesDisabledPoliciesForEveryNetwork`.

2. **A-N2 (major).** В `migration/runner.go` `refuseOtherConfigurations` проверяет чужие истории вне блокировки. Два параллельных `Run` с разными первыми надстройками без файлов оставляют в базе обе истории.
   - Весь `Run` над tenant-базой выполняй под одной сессионной advisory-блокировкой: `pg_advisory_lock(hashtext('metapus_migrations'))` на выделенном соединении (`db.Conn`), снятие в `defer`. Проверка историй, `ensureHistory` и применение миграций идут под ней.
   - `ensureHistory` больше не берёт свою транзакционную блокировку с тем же ключом. Иначе вызов на другом соединении пула заблокирует сам себя.
   - Комментарии и тест критерия 5, которые говорят о блокировке, приведи к новой схеме.
   - Новый интеграционный тест (например `TestRunRefusesASecondAddOnInstalledConcurrently`). На базе с уже применённой конфигурацией одновременно запусти два `Run` с разными надстройками без файлов. Один завершается успешно, другой возвращает `tenant.ErrConfigurationMismatch`. В базе осталась только история победителя.

3. **A-N3.** В `db/configuration/crypto/00002_crypto_outbound.sql` (около строки 2279) сид создаёт iTRX-аккаунт (`cat_crypto_provider_accounts`) для каждой сети, на свежей базе — для EVM Sepolia, хотя iTRX работает с TRON. Удали этот `INSERT … SELECT`: аккаунт iTRX заводит оператор через UI (`docs/operations/public-nile-deployment.md:130`). Если в спецификации или отчёте этот сид назван нужным — поправь отчёт.

4. **A-N4.** В документах остались старые номера миграций крипто. Найди и замени все такие места:
   - `docs/operations/crypto-aml-testnet-emulator.md:22` («применить миграции до 75») — пусть говорит о миграции тенанта текущим бинарником;
   - `crypto-merchant-custody.md:47`, `crypto-aml-runtime.md:35`, `crypto-aml-batches.md:55`, `crypto-aml-resources.md:43` (номера 00061–00073) — ссылкой на SQL-файл, который создаёт объекты (`db/configuration/crypto/0000N_…sql`), или без номера.
   Найди и остальные упоминания старых номеров крипто (`000[1-9][0-9]` в `docs/` в смысле миграций крипто).

5. **A-N5.** `TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL` пропускает переходный DDL.
   - Вынеси разбор строки в функцию и проверяй `ALTER TABLE` без учёта регистра и начальных пробелов.
   - Для `meta/*.sql` запрети `ALTER TABLE` целиком: метабаза — одна миграция.
   - Закрепи отрицательными примерами на строках: `ALTER TABLE tenants ADD CONSTRAINT chk_tenants_status CHECK (...)` в метабазе и `    alter table x add column y int` где угодно.
   - Тела plpgsql с отступом могут содержать `UPDATE`/`DROP`. Не сломай действующие миграции: прогони тест.

6. **L1.** В `db/meta/00001_tenants.sql` у `addon` нет ограничения, хотя у `configuration` есть. Добавь в `CREATE TABLE`: `CONSTRAINT chk_tenants_addon CHECK (addon = '' OR (addon ~ '^[a-z][a-z0-9_]{0,39}$' AND addon <> configuration))`. Добавь проверку в тест, который уже проверяет ограничение `configuration`, а если такого нет — в интеграционный тест метабазы.

Gates после твоего хода запускают и `-run ^TestExchangeRateHistoryVersionsAndFencing$ ./internal/infrastructure/storage/postgres/register_repo/`: убедись, что он проходит с `METAPUS_TEST_ADMIN_DSN`.
