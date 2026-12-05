# 007 — Ключ источника курсов только в пуле интеграций

> План: анализ устаревшего кода перед первым production-релизом, группа 2 · Статус: agreed (раунд 1, Astra; ответы — `design-discussion.md`)

## Зачем
Продукт на стадии MVP: клиентов, стенда и данных, которые надо сохранить, нет. Правило стадии (`.agents/rules/GLOBAL.md` §0) запрещает запасные пути на старый формат и инструменты переноса старых данных.

У источника курсов два способа получить ключ CoinGecko:
- новый — пул аккаунтов интеграций (`integration_pool_id`), где ключи зашифрованы и ротируются;
- старый — реквизит `cat_rate_sources.api_key`: ключ открытым текстом в справочнике, «fallback для источника без пула» (`docs/systems/exchange-rates-design.md:46`).

Ради второго способа платформа держит:
- поле модели, DTO и метаданных формы;
- ветку воркера с заглушкой `"managed-by-integration-pool"`;
- функции переноса `RateSourcesWithOwnKey` и `MoveRateSourceKeyToPool` в `pkg/sdk`;
- их вызов в импорте крипто.

Срез оставляет единственный способ — пул.

## Что входит
1. **Схема.** Из `cat_rate_sources` (`db/migrations/00004_platform.sql`, правка в той же миграции, без переходного DDL) удаляется колонка `api_key` с её `CHECK` и комментарием. Комментарий к `source_type` перечисляет только реально поддерживаемые типы (см. п. 7).
2. **Модель и HTTP.**
   - Из `rate_source.RateSource` удаляются `APIKey` и `SetAPIKey`, а из `Validate` — проверка ключа.
   - Из `dto.CreateRateSourceRequest`/`UpdateRateSourceRequest` удаляется `apiKey`, из `RateSourceResponse` — `apiKeyConfigured`.
   - Запрос с полем `apiKey` отклоняется с 400, как любое неизвестное поле: `jsoncodec` включает `DisallowUnknownFields` (N5).
   - **Снятие пула (N1).** `UpdateRateSourceRequest.IntegrationPoolID` становится `httpvalue.OptionalID`. Пропуск поля сохраняет пул, `null` снимает его, UUID назначает, неверный UUID даёт 400. Сейчас `null` и пропуск одинаково сохраняют прежний пул, поэтому очистка поля в форме молча не работает. `CreateRateSourceRequest` — по тому же типу, если так проще; пропуск и `null` там равны.
   - Метаданные формы больше не содержат поле `apiKey`.
   - Сгенерированные контракты фронта перегенерируются: `go run ./cmd/http-contracts`, проверка — с флагом `-check`.
3. **Репозиторий.**
   - Из `catalog_repo.RateSourceRepo.validatePool` уходит `s.APIKey = nil`.
   - Удаляются `catalog_repo/rate_source_keys.go` (`RateSourceKey`, `RateSourcesWithOwnKey`, `MoveRateSourceKeyToPool`) и его интеграционный тест.
   - Из `pkg/sdk/postgres/catalog_repo` удаляются их алиасы и обёртки.
4. **Воркер курсов.**
   - Из `exchange_rate.Configuration` (`internal/domain/registers/exchange_rate/model.go`) удаляется `APIKey`. Из запроса `register_repo/exchange_rate.go:51` удаляется `COALESCE(rs.api_key,'')`.
   - `rate_feed.Worker`: без пула попытка не идёт в сеть. Она завершается проблемой конфигурации `integration_pool_missing` с сообщением «У источника CoinGecko не выбран пул аккаунтов». Это прежний путь `api_key_missing`: состояние `failed`, остальные задачи воркера продолжаются.
   - С пулом запрос всегда идёт через `integrationhttp.Transport`.
   - `CoinGeckoFetcher.FetchRates` теряет параметр `apiKey`. Заголовок `x-cg-demo-api-key` ставит только профиль интеграции (`profiles/coingecko.go`), сам фетчер его не ставит.
   - Код проблемы `api_key_missing` исчезает из кода и тестов.
   - **Недоступный пул (N2).** Когда транспорт возвращает `PoolUnavailableError` с будущим `RetryAt`, фетчер переносит его в `FetchResult.RetryAt`. Отсрочка по `Retry-After` сохраняется так же, как сейчас при собственном ключе: проверка `next_run_at` для пула из одного аккаунта и `Retry-After: 1800`. Пул выбран, но годного аккаунта нет — попытка без исходящих запросов завершается ошибкой пула. Код `integration_pool_missing` только для отсутствующей ссылки.
   - Проблема `integration_pool_missing` возникает только у выбранного (`sys_settings.exchange_rates.sourceId`) активного источника при наступившей попытке. Пустой выбор и выключенный источник ведут себя как сейчас (N9).
5. **Импорт крипто** (`crypto_integration_repo/import.go`, `cmd/integration-config`).
   - Удаляется перенос ключа источника курсов: сбор `RateSourcesWithOwnKey`, `add("rateSource:"…)`, `MoveRateSourceKeyToPool`, поле `ImportReport.RateSources` и вывод этого счётчика в CLI.
   - Импорт RPC остаётся без изменений.
   - **Лишние сопоставления (N7).** Сейчас импорт молча пропускает сопоставления, которым нет цели RPC. Теперь до первой записи он сверяет ключи карты с целями RPC, которые действительно использует. Любой лишний ключ — `rateSource:X` или опечатка — даёт ошибку. Префикс `rateSource:` нигде не упоминается.
6. **Архитектурный тест** `TestConfigurationsUseThePlatformRateSources` остаётся: конфигурация по-прежнему не называет `cat_rate_sources`. Меняется подсказка: демо-источники приходят в `SeedEnv.RateSources`, соответствия конфигурация заводит `demoseed.MapRate`, источник и пул выбирает администратор (N8).
7. **Типы источников.** Источник курсов допускает пул только для `coingecko`. Проверить, какие `source_type` реально поддержаны (варианты перечисления в `internal/platformcontent/catalogs.go:55`, воркер, сид). Комментарии и описание справочника, обещающие Binance или CoinMarketCap без реализации, привести к правде.
8. **Профили провайдеров.**
   - Комментарий `ProviderDefinition` в `internal/domain/integrations/providers.go:60` и его копия в `pkg/sdk/integrations/integrations.go:46` говорят о «legacy profiles». Они описывают Telegram и SMTP, которые настраиваются в подсистеме автоматизации.
   - Переписать комментарий без слова legacy: что эти профили видны в каталоге провайдеров, а их учётные данные хранит автоматизация.
   - Перенос Telegram и SMTP в пулы — не этот срез.
9. **Фронтенд.**
   - `frontend/components/exchange-rates/rate-source-form.tsx` больше не прячет `apiKey`: поля нет.
   - `frontend/tests/exchange-rates.spec.ts` без `apiKey`/`apiKeyConfigured`.
   - `frontend/tests/token-currency.spec.ts:54` ожидает отправку `apiKey` для CoinGecko. Тест переделывается: черновик с посторонним `apiKey` и метаданные без него, тело сохранения поля не содержит. Фильтр уже есть в `buildCatalogFormPayload`/`projectFormRequest` (N6).
   - `frontend/lib/settings-registry.ts:141` больше не отправляет пользователя вводить ключ в карточке источника. Текст: выберите пул аккаунтов CoinGecko Demo (N9).
10. **SDK 4.0.0.** Удаление попадает в раздел «Удалено» записи 4.0.0 `docs/sdk/CHANGELOG.md`: три символа `catalog_repo` и поле `APIKey` публичного алиаса `registers/exchange_rate.Configuration`. Версия 4.0.0 датирована сегодняшним днём, тега `sdk/v4.0.0` нет, никуда не развёрнута. Так же поступила задача 006. `sdk.APIVersion` не меняется (N8).
11. **Шаблоны окружения (N4).** Из `configs/.env.example` и `single-tenant-deployment/.env.example` удаляется `COINGECKO_DEMO_API_KEY` с комментарием: потребителя в коде нет. В `configs/.env.example` значение непустое — владельцу сообщается, что его стоит отозвать у CoinGecko. Поиск полноты включает скрытые файлы и каталоги поставки.

## Что не входит
- Режим RPC `file` и сам импорт `integration-config` из `chains.json` в БД: инструмент переноса конфигурации, а не ключей курсов. Решение — за владельцем (группа 6 анализа).
- Перенос Telegram и SMTP на аккаунты интеграций.
- Обязательность пула у источника CoinGecko на уровне БД. Сид создаёт источник без пула, а администратор выбирает пул позже; воркер сообщает о его отсутствии.

## Решения
- **Где.** Источник курсов — платформенный справочник (`internal/domain/catalogs/rate_source`, `platformcontent`). Правило 2 из `metapus-architecture`: механизм платформы, конфигурации его не трогают.
- **Миграция.** Колонка удаляется в создающей её платформенной миграции. Стадия MVP разрешает правку, базы пересоздаются (так же поступили задачи 005 и 006). Переходного `ALTER TABLE … DROP COLUMN` нет.
- **Проблема без пула, а не валидация формы.** Источник может существовать до пула (сид, первичная настройка). Обязательность при сохранении сломала бы сид и порядок настройки. Отвергнуто: `CHECK (source_type <> 'coingecko' OR integration_pool_id IS NOT NULL)`.
- **Фетчер не ставит заголовок.** Ключ — забота транспорта интеграций, и тогда у фетчера нет пути, где ключ приходит из другого места. Тест фетчера с локальным сервером проверяет, что заголовка `x-cg-demo-api-key` без транспорта нет.
- **Архитектурный тест остаётся.** Запрет на имя `cat_rate_sources` в конфигурации верен и без инструмента переноса. Удалять страж границы — ослабление.

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции трёх историй, существующие данные и объекты без новых строк | Колонка `cat_rate_sources.api_key` удаляется в `00004_platform.sql`. `ExpectedSchemaVersion` не меняется: нумерация та же. Базы dev и стенда пересоздаются (MVP). |
| HTTP API: тела запросов и ответов, пропуск поля / `null` / пустое значение, сгенерированные контракты фронта | `apiKey` исчезает из запросов `POST/PUT /catalog/rate-sources`, `apiKeyConfigured` — из ответа. Контракты перегенерируются. Поведение лишнего поля — по декодеру (п. 2). |
| Формы и списки фронта: отображение, очистка значения, черновики форм | Поле `apiKey` пропадает из метаданных, и `rate-source-form` его больше не прячет. Черновик с посторонним `apiKey` не попадает в тело: его отсекает фильтр по метаданным (N6). Очистка поля «Пул аккаунтов» снимает пул (`null`, N1). Текст настроек курсов без ключа в карточке (N9). |
| Права: роли, FLS, RLS | Не затрагивает: поле было `writeOnly`. В сидах политик полей, демоданных и `sdktest` пути ключа нет (Astra, N10). |
| Фильтры, поиск в списке, `isNull`/`isNotNull` | Не затрагивает: `apiKey` был `list:false` и не фильтровался. |
| Поиск ссылок и связанные документы | Не затрагивает: ключ не ссылка. |
| Удаление помеченных | Не затрагивает: ссылка на пул (`ON DELETE RESTRICT`) остаётся как есть. |
| Загрузка и выгрузка XLSX | Не затрагивает: у вручную зарегистрированного справочника нет импорта XLSX, экспорт строится из DTO, где поля больше нет (N10). |
| Проведение, регистры | Не затрагивает: регистр курсов меняется только в чтении конфигурации воркера. |
| Хуки, outbox, автоматизации, уведомления | Не затрагивает: Telegram/SMTP меняют только комментарий (п. 8). |
| Отчёты и дерево полей | Не затрагивает: компилятор отчётов исключает `WriteOnly`-поля, а поле исчезает из метаданных. Аудит записи хранит операцию и версию, без значения ключа (N10). |
| Печатные формы | Не затрагивает. |
| Транзакции и конкурентная запись | Не затрагивает: `validatePool` по-прежнему берёт `LockIntegrationConfiguration`, а версия источника — штатная. |
| Многоарендность | Не затрагивает: пул и источник живут в tenant-БД. |
| `pkg/sdk`: публичный API и его версия | Удаляются `catalog_repo.RateSourceKey`, `RateSourcesWithOwnKey`, `MoveRateSourceKeyToPool`. Запись в «Удалено» 4.0.0, `APIVersion` прежняя (п. 10). |

## Файлы
| Файл | Что |
|---|---|
| `db/migrations/00004_platform.sql` | без `api_key`; комментарий `source_type` |
| `internal/domain/catalogs/rate_source/model.go`, `model_test.go`, `definition.go` | без ключа |
| `internal/infrastructure/http/v1/dto/rate_source.go`, `rate_source_test.go` | без `apiKey`/`apiKeyConfigured` |
| `internal/infrastructure/storage/postgres/catalog_repo/rate_source.go` | без обнуления ключа |
| `internal/infrastructure/storage/postgres/catalog_repo/rate_source_keys.go`, `rate_source_keys_integration_test.go` | удалить |
| `pkg/sdk/postgres/catalog_repo/catalog_repo.go` | без трёх символов |
| `internal/domain/registers/exchange_rate/model.go` | `Configuration` без `APIKey` |
| `internal/infrastructure/storage/postgres/register_repo/exchange_rate.go` | запрос без `api_key` |
| `internal/infrastructure/rate_feed/worker.go`, `coingecko.go`, `coingecko_test.go`, `worker_integration_test.go` | только пул; `integration_pool_missing` |
| `internal/configuration/crypto/infrastructure/storage/postgres/crypto_integration_repo/import.go`, `import_integration_test.go`, `cmd/integration-config/main.go` | без источников курсов |
| `internal/architecture/sdk_boundary_test.go` | подсказка теста |
| `internal/domain/integrations/providers.go`, `pkg/sdk/integrations/integrations.go` | комментарий профилей |
| `internal/platformcontent/catalogs.go` | типы источников, если обещают нереализованное |
| `frontend/components/exchange-rates/rate-source-form.tsx`, `frontend/tests/exchange-rates.spec.ts`, `frontend/**/generated/*` | без `apiKey` |
| `internal/infrastructure/http/v1/dto/rate_source.go` | `IntegrationPoolID` в обновлении — `httpvalue.OptionalID` |
| `internal/infrastructure/integrations/` (только чтение) / `rate_feed/coingecko.go` | `PoolUnavailableError.RetryAt` → `FetchResult.RetryAt` |
| `frontend/tests/token-currency.spec.ts`, `frontend/lib/settings-registry.ts` | без ключа источника |
| `configs/.env.example`, `single-tenant-deployment/.env.example` | без `COINGECKO_DEMO_API_KEY` |
| `docs/METADATA.md` | реквизиты и типы источника курсов |
| документы — см. «Документация» | |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | В свежей схеме у `cat_rate_sources` нет колонки `api_key` | `./internal/infrastructure/storage/postgres/migration` · `TestFreshSchemaHasNoRateSourceKey` | После `Run` в `information_schema.columns` для `cat_rate_sources` нет `api_key`, а `integration_pool_id` есть |
| 2 | Выбранный активный источник без пула не ходит в сеть и сообщает `integration_pool_missing`; пустой выбор и выключенный источник — как прежде | `./internal/infrastructure/rate_feed` · `TestRateWorkerReportsAMissingPool` (интеграционный) | URL CoinGecko и настоящий профиль, под транспортом — записывающий `Base` RoundTripper (N3). Активное соответствие, наступившая попытка, промах кэша. (а) выбранный активный источник без пула — 0 вызовов, `failed`, единственная проблема `integration_pool_missing`, в том числе при нуле соответствий. (б) пустой выбор источника и выключенный источник — без этой проблемы и без вызовов, как сейчас. (в) снятие пула после работы с пулом (через `null`, кр. 6) — снова `integration_pool_missing`, даже при свежей котировке в кэше. |
| 3 | С пулом ключ ставит только транспорт, ротация подхватывается без рестарта | `./internal/infrastructure/rate_feed` · `TestRateWorkerReloadsConfigurationAndPreservesPartialResults` (переделанный) | Тот же записывающий RoundTripper. Запросы несут `x-cg-demo-api-key` с ключом первого аккаунта. После замены ключа аккаунта и промаха кэша — с новым ключом. Частичный результат сохраняется, как прежде. |
| 4 | Отсрочка по `Retry-After` и недоступный пул | `./internal/infrastructure/rate_feed` · `TestRateWorkerKeepsTheRetryAfterOfAnExhaustedPool` | Пул из одного аккаунта, ответ 429 с `Retry-After: 1800` — `next_run_at` отложен на 30 минут (`PoolUnavailableError.RetryAt`). Пул без годного аккаунта — 0 вызовов, ошибка пула, а не `integration_pool_missing`. |
| 5 | Фетчер сам заголовок не ставит | `./internal/infrastructure/rate_feed` · `TestCoinGeckoFetcherLeavesAuthorizationToTheTransport` | `FetchRates` без транспорта шлёт запрос без заголовка `x-cg-demo-api-key`, разбор ответа прежний |
| 6 | HTTP: ключа нет, пул снимается | `./internal/platformcontent` · `TestRateSourceRoutesHaveNoAPIKeyAndClearThePool` (интеграционный, маршруты) | POST и PUT с верхнеуровневым `apiKey` (строка, `null`, `""`) → 400; тот же запрос без `apiKey` → успех. В ответе нет `apiKey`/`apiKeyConfigured`. PUT с последующим чтением: пропуск `integrationPoolId` сохраняет пул, `null` снимает, UUID назначает, неверный UUID → 400. |
| 7 | Привязка пула проверяется | `./internal/infrastructure/storage/postgres/catalog_repo` · `TestRateSourceRepoRejectsForeignPools` (интеграционный) | Через `RateSourceRepo.Create/Update` отказ для пула другого провайдера, помеченного пула и пула у источника `manual`; прежняя ссылка сохраняется (N10) |
| 8 | Метаданные платформы без `apiKey` | `./internal/platformcontent` · `TestRateSourceMetadataHasNoAPIKey` | Описание справочника `rate_source` из реестра платформы не содержит поля `apiKey` |
| 9 | Импорт крипто отклоняет лишние сопоставления и не знает источников курсов | `crypto_integration_repo` · `TestImportIsAtomicAndRepeatable` (без `LEGACY-CG`, повтор и dry-run сохранены) + `TestImportRejectsUnusedBindings` | Смешанный ввод: валидный RPC и лишний ключ (`rateSource:X`, затем опечатка цели RPC). Ошибка до записи, нет новых аккаунтов, пулов, подключений, режим сети прежний. `ImportReport` без `RateSources`. |
| 10 | В SDK нет инструментов переноса | `go build ./...` + поиск в отчёте | Целые имена `RateSourcesWithOwnKey`, `MoveRateSourceKeyToPool`, `RateSourceKey`, `api_key_missing`, `COINGECKO_DEMO_API_KEY` не встречаются в действующем коде, тестах, шаблонах окружения (включая скрытые файлы) и документах. Исключения: история CHANGELOG и архивы consensus. |
| 11 | Страж границы цел | `./internal/architecture` · `TestConfigurationsUseThePlatformRateSources` | Тест зелёный с новой подсказкой. Пробная строка `cat_rate_sources` в рабочем коде конфигурации его роняет (мутация в отчёте). |
| 12 | Фронтенд без ключа | Playwright: `npx playwright test tests/exchange-rates.spec.ts tests/token-currency.spec.ts` + `npm run test:unit` + typecheck проекта | Форма источника без `apiKey`; черновик с посторонним `apiKey` не попадает в тело сохранения; текст настроек курсов без ключа в карточке |
| 13 | Контракты синхронны | `go run ./cmd/http-contracts -check` | Совпадают для всех конфигураций |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/...
go test -short ./internal/domain/catalogs/rate_source/... ./internal/infrastructure/http/v1/dto/... ./internal/infrastructure/rate_feed/... ./internal/platformcontent/... ./pkg/sdk/...
golangci-lint run ./...
go run ./cmd/http-contracts -check
make check-configurations
```

Интеграционные — файл `integration` задачи. Браузерные — команда критерия 12: gates запускают только `test:unit`, этот прогон Sol и Lead выполняют явно и прикладывают вывод (N6, `tooling_gap`).

## Документация
- `docs/systems/exchange-rates-design.md:46,48,116` — нет fallback на `api_key` и очистки при импорте. Без пула — проблема `integration_pool_missing`.
- `docs/systems/exchange-rates.md:14–17,34` — последовательность первичной настройки: создать источник или взять демо-источник (`SEED_DEMO_DATA`), выбрать его в настройках, создать аккаунт CoinGecko Demo и пул, назначить пул в карточке. Диагностика «Не выбран пул» (N9).
- `docs/METADATA.md:342,1131` — реквизиты источника без ключа, типы — только реализованные.
- `docs/operations/integration-accounts.md:26,186,196,211,233` — импорт без «старого реквизита CoinGecko» и без примера `rateSource:COINGECKO`, лишние сопоставления отклоняются. Пул CoinGecko выбирается в форме источника.
- `docs/sdk/README.md:57` — абзац о переносе ключа удалить. `docs/sdk/CHANGELOG.md` — «Удалено» в 4.0.0.
- `.agents/skills/metapus-architecture/SKILL.md:98` и `references/boundaries.md:92` — строка правила без инструментов переноса.
