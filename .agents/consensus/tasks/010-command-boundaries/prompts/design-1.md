# Задача 010, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/010-command-boundaries/spec.md`. Задача убирает последние исключения из `internal/architecture/configuration_commands_test.go`: платформенная команда `cmd/integration-test` импортирует крипто, десять команд конфигураций берут платформу из `internal/*` мимо `pkg/sdk`.

Контекст. Стадия MVP: клиентов и стенда нет. Слои совместимости запрещены (`.agents/rules/GLOBAL.md` §0, `docs/reference/development-rules.md` §0). Списки исключений архитектурных тестов должны быть пусты.

Прочитай:
- `internal/architecture/configuration_commands_test.go` целиком, `internal/architecture/sdk_boundary_test.go` (`TestSDKIsAFacade`);
- все `cmd/aml-*`, `cmd/crypto-ingestion-monitor`, `cmd/crypto-preflight`, `cmd/crypto-record-wallet-funding`, `cmd/integration-config`, `cmd/public-test-bootstrap/db.go`, `cmd/http-contracts/main.go`, `cmd/integration-test/main.go`;
- `internal/infrastructure/storage/postgres/pool.go`, `json_codec.go`, `tx_manager.go`, `internal/infrastructure/tenantdb/context.go`, `internal/infrastructure/http/v1/middleware` (как сервер привязывает тенанта: `TenantDB`, `BindTenant`), воркер — как он кладёт tenant-базу в контекст;
- `pkg/sdk/postgres`, `pkg/sdk/tenant`, `pkg/sdk/configuration`, `pkg/sdk/migration`, `pkg/sdk/telemetry`, `pkg/sdk/sdk.go`, `docs/sdk/README.md` (раздел о командах и версионирование), `docs/sdk/CHANGELOG.md`;
- `.agents/consensus/bin/gates` (функция `integration`: строки `integration` идут через `cmd/integration-test`).

Оцени:
1. Полноту: все ли импорты из `knownConfigurationCommandPlatformImports` закрываются предложенным API; нет ли платформенного символа, который команда использует, а спецификация не назвала.
2. `ConnectTenant`: сигнатура, пакет, семантика (`MinConns = 0`, `Ping`, привязка `tenantdb.WithPool` + `tenant.WithTxManager`). Совпадает ли привязка с тем, что ждут репозитории крипто, которые зовут команды (`crypto_repo`, `cryptoapp`, `merchant_provisioning`): нужен ли им ещё тенант в контексте (`tenant.WithTenant`), регистр метаданных, что-то ещё, что сервер или воркер кладут, а команда сейчас не кладёт.
3. `public-test-bootstrap configure-db`: перевод с `pgx.Tx` на `RunInTransaction` и `Querier` — не меняет ли он семантику (уровень изоляции, `statement_timeout` 30 с по умолчанию на длинных операторах, advisory-блокировки).
4. Перенос `integration-test` в команды конфигурации вместо обобщения раннера.
5. Версию `pkg/sdk` 4.1.0 и `APIVersion` крипто 4.1.0.
6. Критерии приёмки: докажут ли тесты утверждения, не пропущены ли состояния.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, …
