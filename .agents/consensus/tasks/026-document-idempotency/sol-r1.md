## Сделано

Реализован срез **026 — идемпотентность команд документов**. Все 13 критериев приёмки покрыты тестами и прошли проверку.

| Пункты спецификации | Реализация |
|---|---|
| 1, 7 | `route_helpers.go` — необязательный ключ на восьми стандартных изменяющих маршрутах документа. |
| 2 | `middleware/idempotency.go` — документы вызывают `Executor.Execute` без `FailureMapper`. Ошибка откатывает команду вместе с ключом. |
| 3, 4 | `handlers/document_presenter.go`, `handlers/document.go` — общая проекция ответа, FLS перед разрешением ссылок, повторная авторизация и чтение актуального документа. |
| 5, 6 | `middleware/idempotency.go` — транзакция с представлением ответа без ключа, чтение тела до транзакции, предел 8 МиБ. |
| 8 | Сохранена групповая обязательная идемпотентность treasury без двойной обёртки. |
| 9 | `cryptohandlers/crypto_invoice.go` — добавлен `KeepsOwnCommandBoundary() = true`. |
| 10 | `middleware/idempotency.go` — сохранение и воспроизведение статуса 202, воспроизведение 204 без презентера. |
| SDK | `pkg/sdk/sdk.go`, `sdk_test.go` — версия 5.10.0. |
| Документация | Обновлены `04-request-lifecycle.md`, `sdk/CHANGELOG.md`, `trade/README.md`, `automotive/architecture.md`, `crypto-processing-architecture.md`. |

Общий механизм размещён в платформе согласно правилу 2 `metapus-architecture`. Использованы существующие `Executor`, транзакции через контекст и `ReplayPresenter`.

Дополнительных стандартных команд со строгой вложенной изоляцией или записью вне базы тенанта не обнаружено.

## Критерии приёмки

Для краткости в матрице используются обозначения пакетов:

- **Trade** — `./configurations/trade/content`
- **Handlers** — `./internal/infrastructure/http/v1/handlers`
- **Routes** — `./internal/infrastructure/http/v1`
- **Middleware** — `./internal/infrastructure/http/v1/middleware`
- **Contracts** — `./cmd/http-contracts`

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | Trade · `TestDocumentCommandsAreIdempotent/create` | Два POST с одним ключом возвращают 201 и одинаковый ID. Второй ответ помечен replay. Одна строка ПКО, счётчик серии увеличен на один, одно событие создания. |
| 2 | Trade · `TestDocumentCommandsAreIdempotent/create_posted` | Создание с `postImmediately=true` и повтор. Один проведённый ПКО, по одному движению денег и расчётов, остаток 300 при сумме 300. |
| 3 | Trade · `TestDocumentCommandsAreIdempotent/{update,repost,post,unpost,deletion_mark,delete}` | Для каждой команды первый вызов увеличивает версию и журнал. После повтора неизменны версия, движения, события и счётчик серии. Сохранены исходные статусы, DELETE возвращает 204 без тела. |
| 4 | Handlers · `TestDocumentCommandReplay/copy` | Два вызова `POST /:id/copy` возвращают 201 с одним новым ID. В БД оригинал и одна копия, два номера, два события, два колбэка коммита. |
| 5 | Trade · `TestDocumentCommandsAreIdempotent/{reused,in_progress}` | Изменённая сумма возвращает 409 `IDEMPOTENCY_KEY_REUSED`, документ неизменен. Барьер в хуке удерживает первую транзакцию, конкурентный повтор возвращает 409 `IDEMPOTENCY_IN_PROGRESS` с положительным `retryAfterSeconds`. |
| 6 | Trade · `TestDocumentCommandsAreIdempotent/failure_is_not_stored` | РКО сверх остатка возвращает 422 без движений и строки ключа. После пополнения тот же ключ проводит РКО с 200 без replay. Конфликт версии 409 и обёрнутый в 400 `PgError` 40P01 не сохраняются. Повтор после 40P01 успешен. |
| 7 | Handlers · `TestDocumentReplayReauthorizes` | Отзыв права чтения и ограничение RLS дают 403. FLS скрывает ранее сохранённое поле и исключает его из разрешения ссылок. Архивированный результат читает актуальные данные. Другой пользователь с тем же ключом создаёт новый документ. |
| 8 | Handlers · `TestDocumentResponseFailureRollsBack/{key=,key=key}` | Сбой `resolveRefs` с ключом и без него возвращает 500. После создания отсутствуют документ, номер, outbox, журнал и ключ, `OnCommit` не вызван. После записи сохранены прежние версия и данные. |
| 9 | Handlers · `TestDocumentCommandBody` | Для обоих режимов 7 МиБ принимаются с 201, 9 МиБ отклоняются с 413 до обработчика. При остановленном чтении тела без ключа `pg_stat_activity` подтверждает отсутствие открытой транзакции. |
| 10 | Routes · `TestDocumentCommandGuardAlsoProtectsCustomFinancialRoutes`, `TestRequiredDocumentIdempotencyIsNotWrappedTwice` | Собственный финансовый маршрут защищён. На стандартном маршруте обработчика с рабочим презентером без ключа получен `IDEMPOTENCY_KEY_REQUIRED`, с ключом — ровно одна попытка `Acquire`. |
| 11 | Middleware · `TestCommandReplayKeepsAccepted` | Первый вызов и повтор возвращают 202 с одинаковым телом. Только повтор имеет `Idempotent-Replayed: true`. Обработчик вызван один раз. |
| 12 | Handlers · `TestDocumentIdempotencyScope` | Контрольный обработчик открывает транзакцию и сохраняет ключ. `KeepsOwnCommandBoundary` исключает оба эффекта. При сбое ссылок с ключом и без него документ сохраняется один раз, ответ 201 соблюдает FLS. Batch-action не сохраняет ключ. |
| 13 | Contracts · `TestDocumentHandlersDeclareTheirCommandBoundary` | Собраны обработчики none, crypto, trade и automotive. Для каждого проверен рабочий презентер либо собственная граница. Для CryptoInvoice обязательно подтверждена собственная граница. |

## Проверки

**Все обязательные команды завершились с кодом 0.**

| Команда | Результат и последние строки вывода |
|---|---|
| `go build ./... && go vet ./... && go vet -tags integration ./...` | ✅ Код 0. Предупреждение кеша Go — `operation not permitted`. |
| `go test -short ./internal/architecture/...` | ✅ `ok .../internal/architecture 0.914s` |
| `go test -short ./internal/infrastructure/http/v1/... ./configurations/trade/...` | ✅ Все тестируемые пакеты прошли. Последняя строка — `.../settlement_parties_repo [no test files]`. |
| `golangci-lint run ./internal/infrastructure/http/... ./configurations/trade/...` | ✅ `0 issues.` |
| `go run ./cmd/http-contracts -check` | ✅ `Verified 243 registered HTTP contracts and schemas of automotive` |
| `make check-configurations` | ✅ Все четыре конфигурации собраны. Последняя строка — `Verified 243 registered HTTP contracts and schemas of automotive`. |
| `go test -short ./pkg/sdk ./cmd/http-contracts` | ✅ `ok .../pkg/sdk (cached)` и `ok .../cmd/http-contracts 0.615s` |
| `frontend/` · `npx tsc --noEmit` | ✅ Код 0, вывод пуст. |
| `frontend/` · `npm run test:unit` | ✅ `255 passed (1.8s)` |
| `git diff --check` | ✅ Код 0, вывод пуст. |

Контракты проверены для всех конфигураций:

```text
Verified 235 registered HTTP contracts and schemas of none
Verified 491 registered HTTP contracts and schemas of crypto
Verified 311 registered HTTP contracts and schemas of trade
Verified 243 registered HTTP contracts and schemas of automotive
```

### Интеграционные тесты

Выполнена команда с указанным DSN:

```bash
METAPUS_TEST_ADMIN_DSN='postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable' \
  go run ./cmd/integration-test -v ./internal/infrastructure/http/v1/... ./configurations/trade/... ./configurations/crypto/...
```

**80 пакетов успешно, 1 581 тест верхнего уровня прошёл, один пропущен, падений нет.**

Последние строки:

```text
PASS
ok  github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/vaultclient  1.280s
```

После исправления замечания линтера отдельно повторно прогнаны все интеграционные сценарии приёмки.

```text
--- PASS: TestDocumentCommandsAreIdempotent/in_progress (3.87s)
--- PASS: TestDocumentCommandsAreIdempotent/failure_is_not_stored (0.86s)
PASS
ok  github.com/alex-bogatiuk/metapus/configurations/trade/content  13.792s
```

## Отступления

- **Критерий 13.** Архитектурный тест размещён в `cmd/http-contracts/document_command_boundary_test.go` рядом с существующими проверками маршрутов собранных конфигураций. Прямой импорт конфигураций из `internal/architecture` нарушил бы правило `TestPlatformTestsDoNotImportConfiguration`.
- **Критерий 10.** Число вызовов `Acquire` измерено через `pgx.QueryTracer` по попыткам вставки в `sys_idempotency` реального `CommandRepository`. Каждому `Acquire` соответствует одна такая попытка. Дополнительная точка внедрения в production-код не потребовалась.
- **Интеграционное окружение.** `TestTRC20SweepReserveLiveAcceptance` штатно пропущен с сообщением `TRON sweep reserve live acceptance environment is not configured`. Все тесты среза 026 выполнены.
- **Кеш Go.** При сборке Go сообщил об ограничении записи stat cache в `~/go/pkg/mod`. Сборка, vet и проверки конфигураций завершились успешно.

Чужая правка `cmd/scaffold/register_import_measure_integration_test.go` и содержимое `.agents/` не изменялись. Исходный `frontend/next-env.d.ts` восстановлен после сборок и побайтово проверен. Выбор конфигурации фронтенда возвращён к `trade`.

Коммитов нет, ветка не менялась.

## Вопросы к архитекторам

Нет.