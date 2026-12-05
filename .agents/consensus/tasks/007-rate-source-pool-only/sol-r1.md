## Сделано

- CoinGecko получает ключ только из пула аккаунтов интеграций. Собственный ключ удалён из `00004_platform.sql`, модели, HTTP DTO, метаданных и фронтенда. `PUT` с `integrationPoolId: null` снимает пул.
- Воркер записывает `integration_pool_missing` для выбранного активного источника без пула. Транспорт подставляет ключ аккаунта, а фетчер передаёт `Retry-After` в расписание следующей попытки.
- Из SDK и импорта крипто удалён перенос ключей источников. Импорт RPC отклоняет неиспользованные сопоставления до записи. HTTP-контракты перегенерированы, документация и CHANGELOG SDK 4.0.0 обновлены.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка | Результат |
|---|---|---|---|
| 1 | `./internal/infrastructure/storage/postgres/migration` · `TestFreshSchemaHasNoRateSourceKey` | После `Run` в свежей схеме есть `integration_pool_id`, колонки `api_key` нет. | Прошёл |
| 2 | `./internal/infrastructure/rate_feed` · `TestRateWorkerReportsAMissingPool` | Выбранный активный источник без пула получает `failed` с единственной проблемой `integration_pool_missing` при нуле и при наличии активных соответствий. Без выбора и при выключенном источнике попытка не запускается. После снятия пула через `null` свежий кэш не скрывает проблему. Во всех этих случаях исходящих запросов нет. | Прошёл |
| 3 | `./internal/infrastructure/rate_feed` · `TestRateWorkerReloadsConfigurationAndPreservesPartialResults` | Настоящий профиль ставит ключ первого аккаунта. После замены ключа и истечения кэша тот же воркер отправляет новый ключ и сохраняет пригодную котировку из частичного ответа. | Прошёл |
| 4 | `./internal/infrastructure/rate_feed` · `TestRateWorkerKeepsTheRetryAfterOfAnExhaustedPool` | Единственный аккаунт получает 429, `next_run_at` сдвигается на 1800 секунд. Повтор при исчерпанном пуле и попытка с выключенным аккаунтом дают ошибку пула без сетевого вызова. Сохранённая котировка остаётся пригодной. | Прошёл |
| 5 | `./internal/infrastructure/rate_feed` · `TestCoinGeckoFetcherLeavesAuthorizationToTheTransport` | Локальный сервер получает запрос без `x-cg-demo-api-key`. Тест проверяет точность цены и обработку частичного ответа. | Прошёл |
| 6 | `./internal/platformcontent` · `TestRateSourceRoutesHaveNoAPIKeyAndClearThePool` | POST и PUT отклоняют `apiKey` со строкой, `null` и `""` ответом 400. Запросы без поля успешны, оба поля ключа отсутствуют в ответах. После PUT и GET подтверждены сохранение пула при пропуске, снятие через `null`, назначение по UUID и сохранение прежней записи после неверного UUID. | Прошёл |
| 7 | `./internal/infrastructure/storage/postgres/catalog_repo` · `TestRateSourceRepoRejectsForeignPools` | `Create` и `Update` отклоняют пул другого провайдера, помеченный пул и привязку к `manual`. После отказа при обновлении прежняя ссылка, тип и версия сохраняются. | Прошёл |
| 8 | `./internal/platformcontent` · `TestRateSourceMetadataHasNoAPIKey` | В реестре платформы у `rate_source` есть `integrationPoolId`, поля `apiKey` нет. | Прошёл |
| 9 | `crypto_integration_repo` · `TestImportIsAtomicAndRepeatable`, `TestImportRejectsUnusedBindings` | Сухой прогон откатывается, повторный импорт идемпотентен, в JSON-отчёте нет `rateSources`. Валидный RPC вместе с `rateSource:X`, опечаткой или сопоставлением для подключения без ключа отклоняется. После фиксации транзакции аккаунты, пулы и подключения отсутствуют, режим сети остаётся `file`. | Прошли |
| 10 | `go build ./...` и поиск целых имён | Перечисленные имена удалены из рабочего кода, тестов, шаблонов и `docs/` за пределами истории CHANGELOG. Остатки в `.agents/` и локальном окружении перечислены ниже. | Сборка прошла, поиск с отступлением |
| 11 | `./internal/architecture` · `TestConfigurationsUseThePlatformRateSources` | Страж принимает рабочее дерево и отклоняет пробный литерал `cat_rate_sources` в рабочем пакете `trade`. | Прошёл, мутация обнаружена |
| 12 | Playwright · `tests/exchange-rates.spec.ts`, `tests/token-currency.spec.ts` | Форма показывает выбор пула и сохраняет его без поля ключа. Посторонний `apiKey` отбрасывается при сборке тела из черновика. Настройки направляют администратора к пулу CoinGecko Demo. | 13 из 13 прошли |
| 13 | `go run ./cmd/http-contracts -check` | Контракты совпадают для `none`, `crypto`, `trade` и `automotive`. | Прошёл |

## Проверки

- `go build ./...`, `go vet ./...`, `go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/...` и целевые модульные тесты Go из спецификации и файла `unit` — прошли.
- Все 6 команд `go test -tags integration` из файла `integration` — прошли на тестовом PostgreSQL.
- `golangci-lint run ./...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` и `make check-configurations` — прошли для всех четырёх конфигураций.
- `npm run test:unit` — 228 тестов прошли. `npm run typecheck` — прошёл. `npm run lint` — 0 ошибок, одно существующее предупреждение в `auto-form.tsx` о зависимости `basisSource`.

### Playwright, критерий 12

`npx playwright test tests/exchange-rates.spec.ts tests/token-currency.spec.ts` выполнен с Node 22 и Chromium в Linux-контейнере. Локальный Chromium на macOS блокировался при запуске на Mach IPC.

```text
✓ [chromium] rate source saves an account pool without an API key field
✓ [chromium] exchange rate settings direct administrators to the CoinGecko account pool
✓ [chromium] rate source save excludes a stale draft key and hidden requisites

13 passed (10.8s)
```

[Полный вывод Playwright](/tmp/metapus-rates-007.rWVB9E/playwright-final.log)

### Мутация, критерий 11

Пробный Go-файл в `configurations/trade/content` с литералом `"cat_rate_sources"` вызвал `FAIL` и код выхода `1`. Диагностика указала файл, таблицу и новую подсказку про `SeedEnv.RateSources` и `demoseed.MapRate`. После удаления файла тот же тест вернул `ok` и код `0`. [Вывод мутации](/tmp/metapus-rates-007.rWVB9E/mutation.log)

### Найденные и удалённые упоминания, критерий 10

| Имена | Откуда удалены |
|---|---|
| `RateSourcesWithOwnKey`, `MoveRateSourceKeyToPool` | `rate_source_keys.go`, `rate_source_keys_integration_test.go`, фасад `pkg/sdk/postgres/catalog_repo`, импорт крипто, подсказка архитектурного теста и `docs/sdk/README.md`. |
| `RateSourceKey` | Удалённые реализация и интеграционный тест переноса, а также фасад `pkg/sdk/postgres/catalog_repo`. |
| `api_key_missing` | `coingecko.go`, `coingecko_test.go`, `worker_integration_test.go`. |
| `COINGECKO_DEMO_API_KEY` | `configs/.env.example` и `single-tenant-deployment/.env.example`. |

В прежнем `configs/.env.example` был непустой ключ. Рекомендую отозвать его у CoinGecko.

## Отступления

- По вашему запрету на изменение `.agents/` прежние имена остались в `metapus-architecture/SKILL.md:98` и `references/boundaries.md:92`. Это отступление от документальной части критерия 10.
- Расширенный поиск также нашёл непустое назначение в игнорируемом локальном `.env.crypto.local:64`. Это локальная конфигурация за пределами шаблонов поставки. [Вывод поиска](/tmp/metapus-rates-007.rWVB9E/remaining-symbols.log)
- В существующей Playwright-фикстуре токена удалён `isFolder`. Строгий контракт токена уже исключает это поле, а прежнее ожидание роняло обязательный прогон.

## Вопросы к архитекторам

- Нет.