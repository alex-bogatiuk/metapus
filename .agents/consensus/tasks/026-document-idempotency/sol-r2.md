## Сделано

Доработка по ревью цикла 1 выполнена. Все запрошенные проверки прошли. По N2 есть расхождение между требованием к повтору и согласованной областью действия идемпотентности.

| Замечание | Что изменено | Тест |
|---|---|---|
| **N1** | В `document_presenter.go` и `middleware/idempotency.go` настоящий ID и версия передаются в буфер команды отдельно от маскированного JSON. FLS публичного ответа сохранена. | `TestDocumentReplayReauthorizes/hidden_id`, `/hidden_id_and_version` |
| **N2** | Вне транзакции изменяющий ответ пропускает обогащение. Внутри транзакции ошибка обогащения откатывает команду. | `TestDocumentIdempotencyScope/enrichment_after_commit`, `/enrichment_in_transaction` |
| **N4** | В `document_idempotency_integration_test.go` добавлена проверка суммы, проведения, пометки удаления, остатков и движений после первой команды и повтора. | `TestDocumentCommandsAreIdempotent/{update,repost,post,unpost,deletion_mark,delete}` |
| **L1** | Покрыта ветка ошибки представления документа в `Get`. | `TestDocumentResponseFailureOnGet` |
| **N3** | Проверено присутствие ранее пропущенных тестов в интеграционном прогоне. Файл `integration` оставлен без изменений. | `TestRequiredDocumentIdempotencyIsNotWrappedTwice`, 17 тестов Treasury, 4 теста InvoiceCheckout |

## Критерии приёмки

Обозначения пакетов:

- **Trade** — `./configurations/trade/content`
- **Handlers** — `./internal/infrastructure/http/v1/handlers`
- **Routes** — `./internal/infrastructure/http/v1`
- **Middleware** — `./internal/infrastructure/http/v1/middleware`
- **Contracts** — `./cmd/http-contracts`

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | Trade · `TestDocumentCommandsAreIdempotent/create` | Два POST возвращают 201 с одним ID. Одна строка, один номер, одно событие создания. |
| 2 | Trade · `TestDocumentCommandsAreIdempotent/create_posted` | Один проведённый ПКО, один набор движений, остатки кассы +300 и расчётов −300 после создания и повтора. |
| 3 | Trade · `TestDocumentCommandsAreIdempotent/{update,repost,post,unpost,deletion_mark,delete}` | Запись меняет сумму на 400. Перепроведение создаёт движения на 400, остатки +400/−400. Проведение устанавливает `posted` и остатки +300/−300. Отмена снимает `posted` и обнуляет остатки. Пометка и DELETE устанавливают `deletion_mark`. Повтор сохраняет все значения, версию, число движений и событий. |
| 4 | Handlers · `TestDocumentCommandReplay/copy` | Два POST создают одну копию. Одинаковый ID, два номера и события с учётом оригинала. |
| 5 | Trade · `TestDocumentCommandsAreIdempotent/{reused,in_progress}` | Изменённое тело даёт 409 `IDEMPOTENCY_KEY_REUSED`. Конкурентный запрос при остановленном хуке даёт 409 `IDEMPOTENCY_IN_PROGRESS` с `retryAfterSeconds`. |
| 6 | Trade · `TestDocumentCommandsAreIdempotent/failure_is_not_stored` | Недостаток остатка, конфликт версии и обёрнутый `40P01` не сохраняют ключ. Повтор после устранения причины успешен. |
| 7 | Handlers · `TestDocumentReplayReauthorizes`, `/hidden_id`, `/hidden_id_and_version` | Проверены отзыв чтения, RLS, FLS и другой пользователь. При скрытом ID и версии в БД сохраняются настоящие значения. После снятия ограничений повтор возвращает исходный документ до и после архивации. |
| 8 | Handlers · `TestDocumentResponseFailureRollsBack/{key=,key=key}`, `TestDocumentIdempotencyScope/enrichment_in_transaction` | Ошибки ссылок и обогащения откатывают команды с ключом и без него. Проверяются документ, версия, номер, журнал, outbox, ключ и `OnCommit`. |
| 9 | Handlers · `TestDocumentCommandBody` | 7 МиБ принимаются, 9 МиБ отклоняются до обработчика. При остановленном чтении тела транзакции нет. |
| 10 | Routes · `TestDocumentCommandGuardAlsoProtectsCustomFinancialRoutes`, `TestRequiredDocumentIdempotencyIsNotWrappedTwice` | Защищён собственный финансовый маршрут. Без ключа стандартная команда отклоняется, с ключом выполняется один `Acquire`. |
| 11 | Middleware · `TestCommandReplayKeepsAccepted` | Исходный ответ и повтор сохраняют 202. Обработчик выполнен один раз. |
| 12 | Handlers · `TestDocumentIdempotencyScope`, `/enrichment_after_commit`, `/enrichment_in_transaction` | Собственная граница исключает внешнюю транзакцию и запись ключа. Ошибки ссылок подавляются, FLS сохраняется, обогащение после коммита не вызывается. Проверены 201 и одна запись. Под транзакцией ошибка обогащения откатывает запись, последующий успешный повтор не создаёт дубля. |
| 13 | Contracts · `TestDocumentHandlersDeclareTheirCommandBoundary` | Проверены обработчики none, crypto, trade и automotive. Для CryptoInvoice подтверждена собственная граница. |

Дополнительно по **L1** — `Handlers · TestDocumentResponseFailureOnGet`. При ошибке разрешения ссылок GET возвращает 500 без данных документа. После устранения ошибки возвращает 200 с исходным ID.

## Проверки

Все команды завершились с кодом 0.

| Команда | Результат и последние строки |
|---|---|
| `go build ./... && go vet ./... && go vet -tags integration ./...` | ✅ Код 0. Предупреждение кеша Go — `operation not permitted`. |
| `go test -short ./internal/architecture/...` | ✅ `ok .../internal/architecture 1.114s` |
| `go test -short ./internal/infrastructure/http/v1/... ./configurations/trade/...` | ✅ Последняя строка — `.../settlement_parties_repo [no test files]`. |
| `go test -short ./cmd/http-contracts -run TestDocumentHandlersDeclareTheirCommandBoundary -v` | ✅ `PASS` · `ok .../cmd/http-contracts 0.585s` |
| `golangci-lint run ./internal/infrastructure/http/... ./configurations/trade/...` | ✅ `0 issues.` |
| `go run ./cmd/http-contracts -check` | ✅ `Verified 243 registered HTTP contracts and schemas of automotive` |
| `make check-configurations` | ✅ Все четыре конфигурации собраны. Последняя строка — `Verified 243 registered HTTP contracts and schemas of automotive`. |
| `git diff --check` | ✅ Вывод пуст. |

### Интеграционные тесты

```bash
METAPUS_TEST_ADMIN_DSN='postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable' \
go run ./cmd/integration-test -v \
  -run 'Idempoten|Replay|DocumentResponseFailure|DocumentCommand|DocumentIdempotencyScope|InvoiceCheckout|Treasury' \
  ./internal/infrastructure/http/v1/... ./configurations/trade/... ./configurations/crypto/...
```

**88 тестов верхнего уровня прошли, пропусков и падений нет.**

Последние строки:

```text
testing: warning: no tests to run
PASS
ok  github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/vaultclient  1.272s [no tests to run]
```

После уточнения фильтров остатков по измерениям повторно прогнан `TestDocumentCommandsAreIdempotent`:

```text
--- PASS: TestDocumentCommandsAreIdempotent/failure_is_not_stored (0.78s)
PASS
ok  github.com/alex-bogatiuk/metapus/configurations/trade/content  12.820s
```

## Отступления

- **N2 — явный повтор для `KeepsOwnCommandBoundary`.** Согласно пункту 7 спецификации и критерию 12, платформа не сохраняет ключ такого обработчика. Поэтому два принудительно отправленных POST могут создать два документа. Сохранено согласованное поведение. Тест доказывает отсутствие ошибочного 500 после коммита и вызванного им клиентского повтора. Явный повтор с дедупликацией проверен на стандартной границе.
- Go сообщил об ограничении записи stat cache. Все команды сборки и проверки завершились успешно.

Файл `integration`, `.agents/` и чужая правка `cmd/scaffold/register_import_measure_integration_test.go` не изменялись. Исходный `frontend/next-env.d.ts` восстановлен и проверен побайтово. Коммитов нет.

## Вопросы к архитекторам

- **N2.** Достаточно ли проверки отсутствия клиентского повтора после успешного 201 либо требуется отдельная фикстура обработчика с собственной дедупликацией ключей?