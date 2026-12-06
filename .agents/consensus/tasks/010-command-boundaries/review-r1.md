# 010 — ревью, цикл 1

Gates: r1 зелёные (`gates-r1.log`), r2 — после исправлений Lead (`gates-r2.log`) · Интеграционные: три строки `integration` · Покрытие: `coverage-r1.txt` (148 изменённых строк, 69 без покрытия: `run()` команд и однострочные обёртки `pkg/sdk`) · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Astra: `astra-review-1.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestEveryCommandIsClassified`, `TestPlatformCommandsDoNotDependOnConfiguration`, `TestConfigurationCommandsUseThePublicLauncher` | да, `require.Empty` обеих карт |
| 2, 3 | `TestConnectTenantBindsTheTenantDatabase`, `TestConnectTenantRejectsBadInput`, `TestConnectTenantGivesUpWithinItsBudget` (Lead, N4) | да; бюджет подключения и закрытие соединения — после N4 |
| 4 | `TestSDKIsAFacade` + ревью тел обёрток | да |
| 5 | `http-contracts -check` | да |
| 6 | `TestIntegrationDatabaseCarriesPlatformAndCrypto` | да |
| 7 | `TestCompatible`, тесты версий крипто, `none`, стека | да |
| 8 | `TestMonitorContextCarriesTenantID` | да после N2: три формы UUID → каноническая |
| 9 | `TestConfigureDBWritesAllNetworksAtomically` | да; режим доступа сессии — после N1 |
| 10 | `go test -short ./cmd/...` | да |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | astra | major | spec_gap | `cmd/public-test-bootstrap/db.go:65` | `DefaultTxOptions()` ставит явный `READ WRITE`: сессия с `default_transaction_read_only=on` больше не защищает от записи | принято, исправил Lead: `AccessMode` пустой — режим сессии. Подтест «read-only session refuses the writes»: `25006`, состояние сети и журнал записей прежние |
| N2 | astra | major | spec_gap | `cmd/crypto-ingestion-monitor/main.go:106` | `TENANT_ID` в неканонической форме проходит `id.Parse`, но в `AdmissionScope` уходит строка как есть — префикс расходится с воркером | принято, исправил Lead: `monitorContext` получает разобранный `id.ID` и кладёт `String()`; история монитора сохраняет прежний ключ. Тест — каноническая, верхний регистр, без дефисов |
| N3 | astra | minor | spec_gap | `internal/infrastructure/storage/postgres/connect_tenant.go:36` | кроме лимита, команды теряют `pool_max_conn_lifetime`, `pool_max_conn_idle_time`, `pool_health_check_period`, `application_name` из DSN | принято: настройки платформы — осознанно, как у сервера; CHANGELOG перечисляет команды, параметры и значения |
| N4 | astra | minor | tooling_gap | `connect_tenant_integration_test.go:35` | удаление бюджета 10 с или закрытия пула после неудачного `Ping` тесты не заметят | принято, исправил Lead: бюджет — параметр внутренней `connectTenant`; тест с сервером, который принимает соединение и молчит: `ErrTenantDatabaseUnavailable` за бюджет, родитель жив, принятое соединение закрыто |
| L1 | lead | nit | — | `cmd/crypto-ingestion-monitor/main.go` | тест проверяет `monitorContext`, передача в `runtime.Run` видна в коде | записано |
| L2 | lead | nit | — | `cmd/public-test-bootstrap/db.go` | флаг `readyToCommit` ради прежнего текста ошибки `COMMIT` | записано |

Проверка Lead: без исправления N1 подтест read-only падает («An error is expected but got nil»); без бюджета N4 тест ждёт минуту родителя и падает. С исправлениями — зелёные (`gates-r2.log`).

## Итог
На доработку: — (N1–N4 исправил Lead) · Записано без доработки: L1, L2 · Статус: approved при зелёных gates r2
