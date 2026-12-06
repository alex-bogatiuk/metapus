# 010 — обсуждение проекта

Astra, раунд 1: `agree_with_changes`, 10 возражений. Все приняты; spec → agreed, раунд 2 не нужен.

| # | Важность | Решение Lead |
|---|---|---|
| N1 | blocker | принято: `pkg/sdk/json.MarshalIndent` (`public-test-bootstrap/main.go:217, 553`) |
| N2 | blocker | принято: бюджет подключения 10 с внутри `ConnectTenant`, возвращённый контекст — от переданного; монитор передаёт сигнальный контекст |
| N3 | major | принято: `RunInTransactionWithOptions` с `ReadCommitted` и `StatementTimeout = 0` (`tx_manager.go:136` — локальный лимит ставится только при `> 0`). Опыт Lead: `00001_crypto_core.sql` заводит сети Sepolia (и Nile), поэтому `configure-db` проверяется интеграционным тестом на базе с крипто (критерий 9) |
| N4 | major | принято: `ConnectTenant` — привязка базы по DSN. Монитор кладёт ID из проверенного `TENANT_ID` (`tenant.WithTenant`), `AdmissionScope` получает префикс как у воркера (критерий 8). У `crypto-preflight` ID нет — префикс пустой, как сейчас; ID эндпоинтов и пулов — UUID |
| N5 | major | принято: контекст с уже привязанным менеджером или пулом — ошибка до открытия пула |
| N6 | major | принято: `ErrTenantDSNInvalid` / `ErrTenantDatabaseUnavailable` для `errors.Is`; тексты без пользователя, хоста, базы и пароля; `MinConns == 0`, JSONB, `maxConns` 0 и −1 в тестах |
| N7 | major | принято, tooling_gap: `require.Empty` обеих карт; критерий 1 — рабочие файлы; критерий 4 — `./internal/architecture` + ревью тел обёрток |
| N8 | major | принято: отдельная строка `integration` — тест версий обеих историй в базе раннера вне платформы |
| N9 | major | принято: `TestCompatible`, `none_test.go`, `stack_test.go` по `sdk.APIVersion`; пакеты добавлены в проверки |
| N10 | minor | принято: лимит 4 для `aml-*` и `integration-config` — новый, важнее DSN; записать в CHANGELOG |
