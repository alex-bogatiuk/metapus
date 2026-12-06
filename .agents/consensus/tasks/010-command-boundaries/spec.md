# 010 — Команды конфигураций только через `pkg/sdk`

> План: анализ устаревшего кода перед первым production-релизом, группа 5 · Статус: agreed (проектирование, раунд 1)

## Зачем
Стадия MVP (`.agents/rules/GLOBAL.md` §0): исключений в архитектурных тестах быть не должно. В `internal/architecture/configuration_commands_test.go` два непустых списка:
- `knownCommandConfigurationLeaks`. Платформенная команда `cmd/integration-test` импортирует `internal/configuration/crypto/content`.
- `knownConfigurationCommandPlatformImports`. Десять команд конфигураций берут платформу из `internal/*` и `pkg/logger` мимо `pkg/sdk`:
  - `aml-pool-controller`, `aml-testnet-bootstrap`, `aml-testnet-config`, `aml-wallet-provision`;
  - `crypto-ingestion-monitor`, `crypto-preflight`, `crypto-record-wallet-funding`;
  - `integration-config`, `public-test-bootstrap`, `http-contracts`.

Шесть из них вручную открывают пул tenant-базы и кладут менеджер транзакций в контекст. `docs/sdk/README.md:89` прямо называет, чего не хватает: запуска разовой задачи над тенантом в `pkg/sdk`. Потребители — разработчики конфигураций: команда конфигурации из своего репозитория не может импортировать `internal/`.

## Что входит
1. **Подключение команды к tenant-базе — функция платформы.**
   - Новая функция `internal/infrastructure/storage/postgres.ConnectTenant(ctx context.Context, dsn string, maxConns int32) (context.Context, func(), error)`. Она привязывает **базу по DSN**, а не тенанта: запись тенанта из метабазы в контекст не кладётся.
   - **Входные проверки — до открытия пула:**
     - `maxConns < 1` — ошибка;
     - контекст, где уже есть менеджер транзакций (`tenant.GetTxManager`) или пул (`tenantdb.GetPool`), — ошибка. Так вызов внутри транзакции другой базы не подменяет её привязку (N5).
   - **Подключение** (N2):
     - пул открывается через `NewPool` с `DefaultPoolConfig(dsn)`, `MaxConns = maxConns` и `MinConns = 0`. `NewPool` ставит JSON-кодеки, проверяет соединение и сам закрывает пул, если проверка не прошла;
     - на подключение у функции свой бюджет — 10 с от переданного контекста;
     - возвращённый контекст производится от **переданного** контекста, а не от бюджета подключения. Окончание бюджета его не отменяет, а отмена переданного контекста доходит до работы команды.
   - **Привязка** — как у сервера: `tenantdb.WithPool` и `tenant.WithTxManager(NewTxManager(pool))`. Вторым значением функция возвращает закрытие пула.
   - **Ошибки** (N6). Две категории для `errors.Is`, `ErrTenantDSNInvalid` (DSN не разбирается) и `ErrTenantDatabaseUnavailable` (подключение или проверка не прошли), плюс ошибка входных проверок. Текст ни одной ошибки не содержит ни DSN, ни его частей: пользователя, хоста, базы, пароля. При ошибке пул закрыт.
   - Пакет `tenantdb` для функции не подходит: он импортируется из `postgres`, и функция в нём дала бы цикл импорта.
   - Фасад: `pkg/sdk/postgres.ConnectTenant`, `ErrTenantDSNInvalid` и `ErrTenantDatabaseUnavailable` — тонкая обёртка и алиасы.
2. **Команды крипто и тестового стенда — только `pkg/sdk`:** `aml-*`, `crypto-ingestion-monitor`, `crypto-preflight`, `crypto-record-wallet-funding`, `integration-config`, `public-test-bootstrap`.
   - `id`, `json`, `types`, `secretfile`, `tenant`, `logger` берутся из `pkg/sdk/...`, где эти алиасы уже есть.
   - `pkg/sdk/json` получает `MarshalIndent(v, prefix, indent)` — обёртку над `internal/core/json.MarshalIndent`. Её вызывает `public-test-bootstrap` (N1).
   - Пул, менеджер транзакций и привязка к контексту заменяются на `postgres.ConnectTenant`. Лимиты соединений (N10):
     - сохраняются прежние: `crypto-preflight` — 4, `crypto-ingestion-monitor` — 4, `crypto-record-wallet-funding` — 2, `public-test-bootstrap configure-db` — 2;
     - четыре команды `aml-*` и `integration-config` раньше брали лимит из DSN (`pool_max_conns`) или по умолчанию `pgxpool`. Теперь у них явный лимит 4, и он важнее параметра в DSN. Это осознанное изменение, оно записывается в CHANGELOG.
   - Запросы идут через `postgres.MustGetTxManager(ctx).GetQuerier(ctx)`, `RunInTransaction`, `ReadOnly`. Тип `postgres.Pool` из сигнатур уходит.
   - Сообщения команд об ошибках подключения выбираются по категории (`errors.Is`):
     - `integration-config` по-прежнему различает неверный DSN и недоступную базу;
     - команды `aml-*` теперь узнают о недоступной базе сразу при подключении, а не на первом запросе схемы. Сообщение — прежнее «… database unavailable»;
     - остальные тексты команд не меняются.
   - `crypto-ingestion-monitor`:
     - подключается функцией `ConnectTenant`, ей передаётся сигнальный контекст (бюджет подключения внутри функции);
     - `telemetry.ConfigureMetrics` — новый алиас в `pkg/sdk/telemetry`;
     - в контекст кладётся идентичность тенанта из уже проверенного `TENANT_ID`: `tenant.WithTenant` из `pkg/sdk/tenant`, запись с этим ID. Тогда `AdmissionScope` RPC-эндпоинтов (`crypto_integration_repo/rpc.go:63`) получает тот же префикс, что у воркера, а не пустой (N4).
   - `crypto-preflight` ID тенанта не получает, поэтому `AdmissionScope` у него по-прежнему без префикса. Это не меняется и записывается как известное поведение: ID эндпоинтов и пулов — UUID, ключи не пересекаются.
   - **`public-test-bootstrap configure-db`** (N3):
     - все сети настраиваются в одной транзакции, как сейчас: `RunInTransactionWithOptions` с `DefaultTxOptions()`, `IsolationLevel = ReadCommitted` и `StatementTimeout = 0`. Нулевой лимит сохраняет сессионный `statement_timeout`, а не ставит локальные 30 с;
     - `GetQuerier(txCtx)` берётся внутри callback, цикл по сетям получает его;
     - `configureTenantDatabase` и вызываемые из неё функции принимают `postgres.Querier`, а не `pgx.Tx`.
3. **`cmd/http-contracts` — через `pkg/sdk/configuration`.**
   - `pkg/sdk/configuration` получает алиас типа `HTTPArtifact` и функцию `None()`, пустую конфигурацию платформы (`none.New()`).
   - `http-contracts` больше не импортирует `internal/configuration` и `internal/configuration/none` в рабочих файлах.
   - Тест `cmd/http-contracts/served_metadata_test.go` собирает HTTP-сервер и остаётся тестом с внутренними импортами: правило о `pkg/sdk` действует только для рабочих файлов (N7).
4. **`cmd/integration-test` — команда конфигурации крипто.**
   - Прогон по сути крипто-специфичный: база мигрирует платформу и крипто, обязательный список тестов называет крипто-тесты, снимок финансов — `scripts/ci/write-crypto-financial-snapshot.sh`.
   - Команда переносится из `platformCommands` в `configurationCommands`; имя не меняется (CI, `Makefile`, документы).
   - Миграции — через `pkg/sdk`: `configuration.MigrationOptions` (новая обёртка в `pkg/sdk/configuration`) и `migration.RunAll` (новая обёртка в `pkg/sdk/migration`).
   - `id` — из `pkg/sdk/id`.
5. **Списки исключений пусты.**
   - `knownCommandConfigurationLeaks` и `knownConfigurationCommandPlatformImports` становятся `map[string][]string{}` с комментарием «Keep it empty», как остальные списки пакета.
   - Комментарии с обещанием «each entry goes away once…» удаляются.
   - Тест проверяет пустоту обеих карт явно (`require.Empty`): иначе новое исключение, добавленное вместе с импортом, прошло бы сравнение списков (N7).
6. **`pkg/sdk` 4.1.0** (только добавлено) (N9):
   - `APIVersion`, раздел в `docs/sdk/CHANGELOG.md`;
   - крипто пользуется новым API и объявляет `APIVersion() == "4.1.0"`, её тест это проверяет; торговля и автозапчасти остаются на 4.0.0;
   - тесты, которые записали 4.0.0 как версию платформы, сравнивают с `sdk.APIVersion`: `internal/configuration/none/none_test.go`, тексты ошибок в `internal/configuration/stack_test.go`;
   - `pkg/sdk/sdk_test.go` `TestCompatible`: 4.0.x и 4.1.x приняты; 4.2.0 и чужая мажорная версия отвергнуты.

## Что не входит
- Группа 6: `CanonicalizeLegacyV1` и `MarshalLegacyV1NoHTMLEscape` в `pkg/sdk/json`, replay и historical evidence, перенос крипто в `configurations/`.
- Перенос `internal/configuration/runtime.go` с `pkg/logger` на что-то другое: это платформа, правило о `pkg/sdk` для неё не действует.
- SQL по таблицам крипто в командах крипто: команды конфигурации вправе называть свои таблицы. Вынос запросов в репозитории — не этот срез.
- Общий раннер «прочитай переменную окружения с DSN, подключись, выполни» (`launch.Task`). Команды читают DSN из разных переменных и файлов (`AML_CONTROL_DATABASE_URL`, `DATABASE_URL`, файл состояния стенда) и печатают свои сообщения. Одна функция подключения закрывает дублирование без нового каркаса.
- Чтение записи тенанта из метабазы в командах: они работают с одной базой по DSN. В AML базу и Vault namespace по-прежнему сверяет `sys_crypto_aml_provisioning_identity`.

## Решения
- **Где `ConnectTenant`.** Это механизм (правило 2 «общий механизм, который конфигурация собирает из деталей платформы») — в платформе одной функцией, наружу через `pkg/sdk`. Пример того же хода — `middleware.BindTenant`. Пакет — `storage/postgres`: он владеет `Pool`, `TxManager` и уже импортирует `tenantdb`.
- **База, а не тенант.** У сервера и воркера есть запись тенанта из метабазы, у команд — только DSN. Функция привязывает то, что знает. Идентичность кладёт команда, когда у неё есть проверенный ID и вызываемый код им пользуется (монитор).
- **Бюджет подключения внутри функции.** Отдельный контекст подключения у вызывающего легко перепутать с рабочим: монитор отменял бы рабочий контекст сразу после подключения. 10 с — значение, которое уже стоит у монитора.
- **Отвергнуто: алиасы `NewPool`, `DefaultPoolConfig`, `NewTxManager`, `tenantdb.WithPool` в `pkg/sdk`.** Это вывело бы в публичный API детали сборки, которые конфигурация должна получать готовыми (анти-паттерн «ручная привязка тенанта, сборка `TxManager` над сырым пулом»).
- **Отвергнуто: оставить `integration-test` платформенной и передавать конфигурацию.** У команды один `main`, и он проверяет крипто-тесты. Обобщение на «любую конфигурацию» потребовало бы второй `main` и отдельного списка тестов на каждую конфигурацию — нового механизма без потребителя. Если появится интеграционный прогон торговли, общая часть раннера переедет в `pkg/sdk` тогда.
- **`None()` в `pkg/sdk/configuration`.** «Только платформа» — законная конфигурация для генератора контрактов и для внешних тестов. Через фасад — так же, как `Compose` и `HTTPArtifacts`.

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции трёх историй (`db/migrations/README.md`), существующие данные и объекты без новых строк | Не затрагивает: схема не меняется. `integration-test` применяет те же миграции через обёртку; результат проверяет отдельная строка `integration` (критерий 6) |
| HTTP API: тела запросов и ответов, пропуск поля / `null` / пустое значение, сгенерированные контракты фронта (`http-contracts`) | Генератор меняет только импорты; `go run ./cmd/http-contracts -check` — без изменений в файлах |
| Формы и списки фронта: отображение, очистка значения, черновики форм | Не затрагивает: фронтенд не меняется |
| Права: роли, FLS (политики полей), RLS (`auth-security.md`) | Не затрагивает: команды работают от имени базы, политики к ним не применялись и не применяются |
| Фильтры, поиск в списке, `isNull`/`isNotNull` (`filtering.md`) | Не затрагивает: команды не используют фильтры |
| Поиск ссылок и связанные документы (`related-documents.md`) | Не затрагивает: команды не ищут ссылки |
| Удаление помеченных: план удаления, блокировки, циклы ссылок (`marked-deletion.md`) | Не затрагивает: команды не удаляют помеченные |
| Загрузка и выгрузка XLSX (`data-import.md`) | Не затрагивает: команды не загружают файлы XLSX |
| Проведение, перепроведение, отмена проведения, регистры (`posting-engine.md`) | Не затрагивает: команды вызывают те же репозитории крипто, что и раньше |
| Хуки, outbox, автоматизации, уведомления (`automation-engine.md`, `realtime-notifications.md`) | Не затрагивает: команды не пишут через хуки и outbox платформы |
| Отчёты и дерево полей (`reporting-system.md`) | Не затрагивает: отчётов в командах нет |
| Печатные формы (`printing-system.md`) | Не затрагивает: печатных форм в командах нет |
| Транзакции и конкурентная запись: версия объекта, блокировки (`transactions.md`) | `ConnectTenant` даёт тот же `TxManager`, что сервер: `statement_timeout` 30 с по умолчанию, уровень `ReadCommitted`. `configure-db` — одна транзакция `ReadCommitted` с `StatementTimeout = 0` (сессионный лимит сохраняется); advisory-блокировки внутри прежние. Повторная привязка в контексте с активной транзакцией запрещена |
| Многоарендность (`multi-tenancy.md`) | Привязка базы к контексту команды — тем же `tenantdb.WithPool` + `tenant.WithTxManager`, что у сервера и воркера. Запись тенанта не кладётся, кроме монитора (ID из `TENANT_ID`). Метабазу команды не читают |
| `pkg/sdk`: публичный API и его версия | Добавлены `postgres.ConnectTenant`, `postgres.ErrTenantDSNInvalid`, `postgres.ErrTenantDatabaseUnavailable`, `json.MarshalIndent`, `telemetry.ConfigureMetrics`, `configuration.HTTPArtifact`, `configuration.None`, `configuration.MigrationOptions`, `migration.RunAll`. Версия 4.1.0, CHANGELOG, крипто объявляет 4.1.0 |

## Файлы
| Файл | Что |
|---|---|
| `internal/infrastructure/storage/postgres/connect_tenant.go` | новый: `ConnectTenant`, категории ошибок |
| `internal/infrastructure/storage/postgres/connect_tenant_integration_test.go` | новый: интеграционные тесты (критерии 2, 3) |
| `pkg/sdk/postgres`, `pkg/sdk/json`, `pkg/sdk/telemetry`, `pkg/sdk/configuration`, `pkg/sdk/migration`, `pkg/sdk/sdk.go`, `pkg/sdk/sdk_test.go` | изменить: обёртки, алиасы, `APIVersion`, `TestCompatible` |
| `cmd/aml-*`, `cmd/crypto-ingestion-monitor`, `cmd/crypto-preflight`, `cmd/crypto-record-wallet-funding`, `cmd/integration-config`, `cmd/public-test-bootstrap` | изменить: только `pkg/sdk`, `ConnectTenant` |
| `cmd/public-test-bootstrap/db_integration_test.go` | новый: `configure-db` на базе с крипто (критерий 9) |
| `cmd/http-contracts/main.go` | изменить: `pkg/sdk/configuration` |
| `cmd/integration-test/main.go` | изменить: `pkg/sdk` |
| `internal/architecture/configuration_commands_test.go` | изменить: классификация, пустые списки, явная проверка пустоты |
| `internal/configuration/crypto/content/configuration.go` и его тест | изменить: `APIVersion` 4.1.0 |
| `internal/configuration/none/none_test.go`, `internal/configuration/stack_test.go` | изменить: версия платформы из `sdk.APIVersion` |
| тест результата миграций раннера (критерий 6) | новый, пакет на выбор Sol вне платформы (например `internal/configuration/crypto/content`) |
| `docs/sdk/CHANGELOG.md`, `docs/sdk/README.md`, `docs/systems/extension-api.md` | изменить: см. «Документация» |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | Ни одна платформенная команда не импортирует конфигурацию. Рабочие файлы команд конфигураций берут из платформы только `pkg/sdk` и `extensions`. Исключений нет | `./internal/architecture` · `TestPlatformCommandsDoNotDependOnConfiguration`, `TestConfigurationCommandsUseThePublicLauncher`, `TestEveryCommandIsClassified` | обе карты пусты (`require.Empty`), сравнение с фактическими импортами зелёное; `integration-test` в `configurationCommands` |
| 2 | `ConnectTenant` привязывает базу к контексту как сервер | `./internal/infrastructure/storage/postgres` · `TestConnectTenantBindsTheTenantDatabase` (integration) | в возвращённом контексте `tenant.GetTxManager` и `tenantdb.GetPool` есть; `MaxConns` пула равен переданному, `MinConns == 0`; запись в `RunInTransaction` видна чтению через `GetQuerier`; ошибка fn откатывает запись; JSONB записывается и читается кодеком продукта; `RunInTransactionWithOptions` с `StatementTimeout = 0` и `ReadCommitted` видит `SHOW transaction_isolation = read committed` и отличимый сессионный `statement_timeout`; рабочий контекст жив после 10-секундного бюджета подключения (бюджет в тесте подменяем или проверяется производность контекста от переданного); отмена переданного контекста прерывает запрос; после закрытия запрос падает |
| 3 | Ошибки подключения: категории, без DSN, без привязки | там же · `TestConnectTenantRejectsBadInput` | неразбираемый DSN — `errors.Is(err, ErrTenantDSNInvalid)`; порт без сервера — `ErrTenantDatabaseUnavailable`; `maxConns` 0 и −1 — ошибка; контекст с уже привязанным менеджером и вызов изнутри `RunInTransaction` другой базы — ошибка, исходная привязка и транзакция прежние. Ни в одном тексте ошибки нет пользователя, хоста, имени базы и пароля из DSN (маркеры в DSN уникальны) |
| 4 | Фасад — только обёртки | `./internal/architecture` · `TestSDKIsAFacade` (алиасы типов); ревью Lead — тела новых функций `pkg/sdk` состоят из одного вызова платформы | новые типы — алиасы; новые функции делегируют без логики |
| 5 | Генератор контрактов работает через фасад и выдаёт те же файлы | `go run ./cmd/http-contracts -check` | изменений в сгенерированных файлах нет |
| 6 | Раннер мигрирует базу платформы и крипто через `pkg/sdk` | строка `integration` · тест вне платформы, например `TestIntegrationDatabaseCarriesPlatformAndCrypto` (`internal/configuration/crypto/content`, integration) | в `METAPUS_TEST_DATABASE_DSN`, до любых миграций самого теста, история платформы на `migration.PlatformSchemaVersion`, история крипто — на наибольшей версии `db/configuration/crypto` |
| 7 | Версия 4.1.0 принята, крипто её объявляет | `./pkg/sdk` · `TestCompatible`; `./internal/configuration/crypto/content` · тест `APIVersion`; `./internal/configuration/none`, `./internal/configuration` · тесты версии и стека | `sdk.APIVersion == "4.1.0"`; 4.0.x и 4.1.x приняты, 4.2.0 и 5.0.0 нет; крипто — ровно 4.1.0; `none` и тексты ошибок стека — по `sdk.APIVersion` |
| 8 | Монитор кладёт идентичность тенанта | `./cmd/crypto-ingestion-monitor` · `TestMonitorContextCarriesTenantID` | контекст, который монитор передаёт рабочему циклу, даёт `tenant.GetTenantID == TENANT_ID` (через функцию сборки контекста, которую вызывает `run`) |
| 9 | `configure-db` пишет все сети одной транзакцией прежней семантики | `./cmd/public-test-bootstrap` · `TestConfigureDBWritesAllNetworksAtomically` (integration, своя база с платформой и крипто) | обе сети (Nile и Sepolia) настроены; если вторая сеть падает на базе (например код сети вне каталога), изменений первой нет; внутри транзакции `read committed` и сессионный `statement_timeout` не заменён на 30 с |
| 10 | Поведение команд не меняется | `go test -short ./cmd/...` (существующие `main_test.go` у `public-test-bootstrap`, `crypto-policy-bundle`, `integration-test`) | зелёные без ослабления проверок |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/... ./pkg/sdk/... ./cmd/... ./internal/configuration/ ./internal/configuration/none/... ./internal/configuration/crypto/content/...
golangci-lint run ./cmd/... ./pkg/sdk/... ./internal/infrastructure/storage/postgres/... ./internal/configuration/...
go run ./cmd/http-contracts -check
make check-configurations
```

Интеграционные тесты: строки файла `integration` задачи, их запускают gates через `cmd/integration-test`. Sol дописывает туда строки для критериев 6 и 9.
```bash
METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable \
  go run ./cmd/integration-test -run '^TestConnectTenant' ./internal/infrastructure/storage/postgres/
```

## Документация
- `docs/sdk/CHANGELOG.md`, раздел 4.1.0:
  - по одной строке на каждый новый символ;
  - лимит соединений 4 у `aml-*` и `integration-config` — важнее `pool_max_conns` в DSN.
- `docs/sdk/README.md:89`: вместо «пока открывают пулы сами и записаны в список исключений» — служебные команды конфигурации подключаются к tenant-базе через `postgres.ConnectTenant` (база по DSN, без записи тенанта); исключений нет.
- `docs/systems/extension-api.md:189`: убрать «оставшаяся связь `cmd/integration-test` … в замороженном списке». `integration-test` — команда конфигурации крипто; оба списка пусты.
