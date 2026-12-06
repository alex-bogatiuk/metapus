## Сделано

Команды конфигураций переведены на `pkg/sdk` 4.1.0. Обе карты исключений пусты. Все проверки спецификации и три интеграционных прогона прошли. Запись двух новых строк в файл `integration` заблокирована правами среды.

- [ConnectTenant](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/storage/postgres/connect_tenant.go:25) открывает tenant-базу с отдельным 10-секундным бюджетом подключения и привязывает пул и менеджер транзакций к рабочему контексту.
- `configure-db` сохраняет атомарность настройки Nile и Sepolia. Монитор передаёт `TENANT_ID` рабочему циклу. `integration-test` классифицирован как команда крипто и применяет миграции через SDK.
- Обновлены документация и CHANGELOG SDK. Крипто объявляет 4.1.0, Trade и Automotive — 4.0.0.

### Изменённые файлы

- Команды — `cmd/aml-pool-controller/{main,policy}.go`, `cmd/aml-testnet-bootstrap/main.go`, `cmd/aml-testnet-config/main.go`, `cmd/aml-wallet-provision/main.go`, `cmd/crypto-ingestion-monitor/{main,main_test}.go`, `cmd/crypto-preflight/{main,evidence}.go`, `cmd/crypto-record-wallet-funding/main.go`, `cmd/http-contracts/main.go`, `cmd/integration-config/main.go`, `cmd/integration-test/main.go`, `cmd/public-test-bootstrap/{db,db_integration_test,main,vault}.go`.
- Платформа и конфигурации — `internal/infrastructure/storage/postgres/{connect_tenant,connect_tenant_integration_test}.go`, `internal/architecture/configuration_commands_test.go`, `internal/configuration/crypto/content/{configuration,configuration_test,integration_database_test}.go`, `internal/configuration/none/none_test.go`, `internal/configuration/stack_test.go`.
- SDK — `pkg/sdk/{sdk,sdk_test}.go`, `pkg/sdk/configuration/configuration.go`, `pkg/sdk/json/json.go`, `pkg/sdk/migration/migration.go`, `pkg/sdk/postgres/postgres.go`, `pkg/sdk/telemetry/telemetry.go`.
- Документация — `docs/sdk/{CHANGELOG,README}.md`, `docs/systems/extension-api.md`.

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|---|
| 1 | Границы импортов | `./internal/architecture` · `TestEveryCommandIsClassified`, `TestPlatformCommandsDoNotDependOnConfiguration`, `TestConfigurationCommandsUseThePublicLauncher` | `integration-test` отнесён к конфигурации. Фактические импорты соблюдают границы, обе карты исключений явно проверены на пустоту. |
| 2 | Привязка tenant-базы | `./internal/infrastructure/storage/postgres` · `TestConnectTenantBindsTheTenantDatabase` | Контекст содержит пул и менеджер без записи тенанта. Пул использует переданный максимум и нулевой минимум. Проверены коммит, откат, запись и чтение JSONB кодеком продукта, `read committed` и сессионный таймаут `7s`. Рабочий контекст наследует срок родителя, отмена прерывает активный запрос, закрытие пула блокирует следующий запрос. |
| 3 | Ошибки без DSN и повторной привязки | `./internal/infrastructure/storage/postgres` · `TestConnectTenantRejectsBadInput` | Невалидный DSN и закрытый порт дают разные категории через `errors.Is`. Лимиты `0` и `−1`, контекст только с пулом или менеджером и активная транзакция отклоняются. Ошибки не раскрывают маркеры DSN, исходная привязка и транзакция сохраняются. |
| 4 | Тонкий SDK | `./internal/architecture` · `TestSDKIsAFacade` и ручная сверка diff | Тест проверяет алиасы типов. Самопроверка подтвердила, что каждая новая функция фасада делегирует одним вызовом. |
| 5 | Контракты через фасад | `go run ./cmd/http-contracts -check` | Сгенерированные файлы всех четырёх конфигураций актуальны. |
| 6 | Миграции раннера | `./internal/configuration/crypto/content` · `TestIntegrationDatabaseCarriesPlatformAndCrypto` | До миграций со стороны теста в базе раннера версия платформы равна `migration.PlatformSchemaVersion`, а версия крипто — максимальной версии её встроенных миграций. |
| 7 | SDK 4.1.0 | `./pkg/sdk` · `TestCompatible`, `./internal/configuration/crypto/content` · `TestCryptoKeepsTheConfigurationContract`, `./internal/configuration/none` · `TestKeepsTheConfigurationContract`, `./internal/configuration` · `TestAnAddOnRunsOnlyOnACompatibleBase` | SDK и крипто объявляют 4.1.0. Версии 4.0.x и 4.1.x принимаются, 4.2.0 и 5.0.0 отклоняются. Пустая конфигурация и ошибки стека сверяются с `sdk.APIVersion`. Отдельные тесты Trade и Automotive подтвердили 4.0.0. |
| 8 | Идентичность монитора | `./cmd/crypto-ingestion-monitor` · `TestMonitorContextCarriesTenantID` | Функция, чей результат `run` передаёт рабочему циклу, кладёт проверенный `TENANT_ID` в контекст. `tenant.GetTenantID` возвращает то же значение. |
| 9 | Атомарность `configure-db` | `./cmd/public-test-bootstrap` · `TestConfigureDBWritesAllNetworksAtomically` | При сбое запроса каталога Sepolia изменения Nile откатываются. При успехе обе сети активны, у каждой проверены кошельки, порог свипа и политики. PostgreSQL фиксирует один ID транзакции, `read committed` и исходный таймаут `7s` для записей обеих сетей. |
| 10 | Поведение команд | `go test -short ./cmd/...` · существующие тесты `public-test-bootstrap`, `crypto-policy-bundle` и `integration-test` | Прошли исходные проверки стенда, подписи и верификации пакета политик, изоляции базы и передачи аргументов раннером. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/... ./pkg/sdk/... ./cmd/... ./internal/configuration/ ./internal/configuration/none/... ./internal/configuration/crypto/content/...` — прошёл. Тесты `./configurations/trade/content/...` и `./configurations/automotive/content/...` также прошли.
- `golangci-lint run ./cmd/... ./pkg/sdk/... ./internal/infrastructure/storage/postgres/... ./internal/configuration/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — прошёл.
- `make check-configurations` — прошёл для `none`, `crypto`, `trade` и `automotive`.
- `go run ./cmd/integration-test` с фильтрами `^TestConnectTenant`, `^TestIntegrationDatabaseCarriesPlatformAndCrypto$` и `^TestConfigureDBWritesAllNetworksAtomically$` — все три прогона прошли на PostgreSQL `localhost:55432`.
- Контрольная подстановка `30s` через Go overlay ожидаемо уронила тест критерия 9 на сравнении с `7s`. `git diff --check` прошёл.

## Отступления

- Профиль среды разрешает только чтение [файла integration](/Users/alexandrbogatiuk/GolandProjects/metapus/.agents/consensus/tasks/010-command-boundaries/integration). Запись вернула `operation not permitted`. Обе строки выполнены напрямую через раннер и остаются для добавления в файл.

```text
-run ^TestIntegrationDatabaseCarriesPlatformAndCrypto$ ./internal/configuration/crypto/content/
-run ^TestConfigureDBWritesAllNetworksAtomically$ ./cmd/public-test-bootstrap/
```

- Тексты ошибок подключения теперь содержат безопасные категории SDK вместо подробностей драйвера с возможными частями DSN. Ошибки `BEGIN` и `COMMIT` в `configure-db` могут включать стандартное описание фазы из `TxManager`.

## Вопросы к архитекторам

- Нет.