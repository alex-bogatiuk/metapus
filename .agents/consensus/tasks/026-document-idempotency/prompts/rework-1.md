Доработка по ревью цикла 1 задачи `.agents/consensus/tasks/026-document-idempotency/spec.md`. Сводка ревью — `.agents/consensus/tasks/026-document-idempotency/review-r1.md`, подробности — `astra-review-1.json`.

## Что исправить
- **N1.** `ResourceID` и версия результата команды не должны зависеть от FLS ответа. Обработчик документа передаёт настоящие ID и версию в результат команды отдельно от публичной проекции, например через контекст gin, который читает `commandResponseBuffer`. Ответ клиенту при этом по-прежнему маскируется. Справочники могут остаться как есть, если общий путь их не ломает.
  Тест: политика чтения скрывает `id` (`AllowedFields=["*","-id"]`) → POST с ключом → в `sys_idempotency.resource_id` настоящий ID. Ограничение снимается → повтор с тем же ключом отдаёт документ. То же после архивирования.
- **N2.** Если транзакции в контексте нет (своя граница, обработчик без презентера), изменяющий ответ не вызывает `enrichReadResponse`, как до среза. Ошибки ссылок по-прежнему пишутся в лог, FLS накладывается. Внутри транзакции обогащение остаётся и его ошибка откатывает команду.
  Тест в `TestDocumentIdempotencyScope`: обработчик с `KeepsOwnCommandBoundary` и падающим обогащением → 201, документ один, повтор с ключом второго не создаёт. Обработчик под транзакцией с падающим обогащением → ошибка и откат.
- **N4.** В `configurations/trade/content/document_idempotency_integration_test.go` проверяй ожидаемое состояние после первого вызова каждой операции и его неизменность после повтора:
  - запись и перепроведение — сумма 400;
  - перепроведение — ещё и движения на 400;
  - проведение и отмена — `posted` и вклад в остатки;
  - пометка и удаление — `deletion_mark`.
- **L1.** Тест на ветку ошибки `present` в `Get`.

Файл `integration` задачи Lead уже исправил. Не трогай его.

## Правила
- Ничего сверх списка. Не трогай `cmd/scaffold/register_import_measure_integration_test.go` и `.agents/`, кроме своего отчёта. Ничего не коммить.
- Прогони:
  - проверки раздела «Проверки» спецификации;
  - интеграционные тесты: `go run ./cmd/integration-test -v -run 'Idempoten|Replay|DocumentResponseFailure|DocumentCommand|DocumentIdempotencyScope|InvoiceCheckout|Treasury' ./internal/infrastructure/http/v1/... ./configurations/trade/... ./configurations/crypto/...` с `METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable`.
- В отчёте:
  - по каждому замечанию — что изменено и каким тестом доказано;
  - результаты проверок с последними строками вывода.
