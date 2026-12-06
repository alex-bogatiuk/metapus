# 010 — ревью Lead, цикл 1

Gates r1 зелёные: build, vet, vet-integ, arch, tests, lint, contracts, integration (три строки: `^TestConnectTenant`, `^TestIntegrationDatabaseCarriesPlatformAndCrypto$`, `^TestConfigureDBWritesAllNetworksAtomically$`). Sol не смог дописать две строки в `integration` (песочница) — дописал Lead до gates.

## Матрица критериев (тесты открыты)
- 1: `require.Empty` обеих карт, `integration-test` в `configurationCommands`; рабочие файлы проверены сравнением с фактическими импортами. Да.
- 2: дедлайн возвращённого контекста равен дедлайну родителя (1 мин), а не бюджету 10 с — производность доказана; `MaxConns`, `MinConns == 0`, коммит, откат, JSONB кодеком продукта, `read committed` и сессионные `7s` при `StatementTimeout = 0`, отмена родителя прерывает `pg_sleep`, после закрытия — ошибка. Да.
- 3: категории `errors.Is`, маркеры DSN, `maxConns` 0 и −1, контекст только с пулом / только с менеджером, вызов изнутри транзакции той же и другой базы — привязка и транзакция прежние. Да.
- 6, 9: отдельные интеграционные тесты; у 9 Sol подтвердил, что подстановка `30s` роняет тест (overlay). Да.
- 7, 8, 10: да.

## Покрытие (`coverage-r1.txt`)
69 из 148 изменённых строк без покрытия:
- `run()` команд — механическая замена импортов и подключения, проверяется сборкой и архитектурным тестом; командам без тестов `main` тестов не было и до среза;
- обёртки `pkg/sdk` (`None`, `MigrationOptions`, `RunAll`, `MarshalIndent`, `ConfigureMetrics`) — одна строка делегирования; `None` и `MigrationOptions`/`RunAll` выполняются программами `http-contracts -check` и `integration-test` в gates, вне профиля;
- `configure-db`: ветки неверного DSN и ошибки `COMMIT`, остальное — строки в ветках, которых тест не проходит (повторная настройка с историей кошелька).

## Замечания
- L1 (nit): `TestMonitorContextCarriesTenantID` проверяет `monitorContext`, а не то, что `run` передаёт его в `runtime.Run`; это видно в `main.go:106`. `NewIngestionObserver` контекст не захватывает — RPC грузится в выборке под контекстом `Run`.
- L2 (nit): `configure-db` различает ошибку `COMMIT` флагом `readyToCommit` — ради прежнего текста «commit tenant crypto configuration». Допустимо.

Blocker/major нет.
