## Сделано

Исправлены все девять принятых замечаний ревью цикла 1. Бэкенд, интеграционные тесты, сборки и штатные фронтенд-тесты прошли. **Браузерное подтверждение критерия 16 остаётся за внешними gates** из-за ограничений песочницы.

### Замечания ревью

| # | Что изменено | Тест |
|---|---|---|
| N1 | `auto-form.tsx` — пересчёт после явной смены валюты больше не зависит от `dirty`. Замена черновика серверным снимком отменяет ожидающий пересчёт. | `returning to saved JPY rejects fractional RUB even when minor units match`, `reload discards a pending conversion with the draft` |
| N2 | `auto-form.tsx` — убрана подстановка масштаба 0. До загрузки валюты денежные поля и выбор валюты заблокированы. Количество остаётся доступным для изменения. | `editing quantity before RUB resolves preserves the stored price` |
| N3 | `table-part-editor.tsx` — при смене масштаба сбрасываются история отмены и состояние редактирования ячейки. | `undo cannot restore RUB rows after switching to JPY` |
| N4 | `auto-form.tsx`, `useDocumentCurrency.ts` — пересчёт ожидается только при наличии непустых денежных значений. Документы без денежных полей сохраняются независимо от загрузки масштаба. Добавлены ошибка у валюты и повтор загрузки. | `month closing saves without a resolved currency scale`, `unavailable scale explains blocked save and post and can be retried` |
| N5 | `payments_integration_test.go` — после отмены проведения ПКО перенесён на другую кассу. Проверены отсутствие прежних ссылок из документов и движений, нулевой остаток, единственная блокирующая ссылка `reg_cash_funds_balances.cash_desk_id` и отказ физического удаления. | `TestMoneyAccountsDeletionPlan/balance_only` — PASS |
| L1 | `auto-form.tsx` — «Записать» и «Провести» при блокировке показывают причину через уведомление. | `unavailable scale explains blocked save and post and can be retried` |
| L2 | `payments_integration_test.go` — добавлены проверки БИК с недопустимым символом и длиной более 11 знаков. Ожидается HTTP 400 с полем `bic`. | `TestMoneyAccountsBelongToAnOrganization/invalid_bic` — PASS |
| L3 | `content/money.go` — ручная сборка сервиса кассы заменена на `Configure` с хуком неизменности реквизитов. | `TestMoneyAccountIdentityIsFixed` — PASS |
| L4 | `domain/payments/movements.go` — удалено явное заполнение периода движений. Убрана ставшая ненужной передача даты через `payments.Header` из четырёх моделей документов. | `TestPaymentMovements` — PASS, включая сравнение периода с фиксированной датой документа |

В `frontend/tests/money-currency-scale.spec.ts` сохранены семь исходных сценариев и добавлены шесть новых. Новые сценарии проверяют тело запроса либо отсутствие отправки. Задержка и отказ `resolve-refs` воспроизводятся через `page.route`.

## Критерии приёмки

Сокращения пакетов в таблице:

- `content` — `./configurations/trade/content`
- `payments` — `./configurations/trade/domain/payments`
- `automotive` — `./configurations/automotive/content`
- `frontend/tests` — `frontend/tests/money-currency-scale.spec.ts`

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `content` · `TestCustomerPaymentReducesTheDebt` | Долг покупателя после расходной на 1000, ПКО на 400 и банковского поступления на 700 изменяется 1000 → 600 → −100. Проверены деньги, плательщик, договор и отсутствие договора, разделение организаций. |
| 2 | `content` · `TestPaymentsMoveRegistersByOperation` | Все 12 сочетаний документа и операции. Проверены деньги и оба регистра расчётов, возвраты покупателю и от поставщика в пределах аванса и сверх него. |
| 3 | `content` · `TestPaymentsFollowRepostAndUnpost` | Перепроведение со сменой суммы, кассы, контрагента и договора обнуляет прежнюю комбинацию. Отмена проведения обнуляет новые остатки. |
| 4 | `content` · `TestMoneyCannotGoNegative` | Немедленное проведение и проведение черновиков РКО и банковского списания, отмена, уменьшение и перенос ПКО. При отказах снимки документов, движений и остатков сохраняются. Проверено конкурентное списание. |
| 5 | `content` · `TestPaymentsTakeTheOrganizationFromTheAccount` | Организация пропущена, `null`, нулевая, совпадающая и чужая. Проверены отсутствующая и другая валюта, смена денежного счёта, запись и перепроведение через сервис и HTTP. |
| 6 | `content` · `TestPaymentPartiesAreCheckedAtPosting` | Для четырёх документов проверены контрагент, вид и валюта договора при записи и после сохранения черновика. Проверено проведение с договором `other`. |
| 7 | `payments` · `TestValidatePayments`, `TestCheckValidatesBeforeReading`<br>`content` · `TestInvalidPaymentsAreRejectedOnPosting` | Четыре модели, неположительные суммы, нулевые UUID, чужие операции, обязательность контрагента и допустимость договора. Проверены отказ до чтения зависимостей и повторная проверка при проведении. |
| 8 | `payments` · `TestPaymentMovements` | Сравниваются типизированные движения всех операций, измерения, сумма, направление, регистры и период документа, заполненный платформой. Повторный вызов даёт одинаковые движения. |
| 9 | `content` · `TestMoneyAccountIdentityIsFixed` | Изменение владельца, валюты, номера и БИК отклоняется с `TRADE_MONEY_ACCOUNT_LOCKED`. Повторное чтение подтверждает прежние значения. Проверены импорт, сохранение остатка и допустимые изменения. |
| 10 | `content` · `TestMoneyAccountsBelongToAnOrganization`, `/invalid_bic` | Обязательный владелец, уникальность кода внутри организации, нормализация номера и БИК, ошибочные номер и БИК, дубли с БИК и без него, снятие пометки, конкурентное создание и импорт. |
| 11 | `content` · `TestPaymentsAreScopedByOrganization` | Профиль организации B видит только её объекты. Чтение и изменение ПКО A, создание с кассой A возвращают 403. Создание с кассой B успешно. |
| 12 | `content` · `TestPaymentMovementsFollowFieldPolicy` | Для ПКО и банковского списания проверено скрытие `amount` в обоих движениях и `counterparty_id` в расчётах. Посторонняя политика сохраняет доступность остальных измерений. |
| 13 | `content` · `TestMoneyAccountsDeletionPlan/{unused,draft,posted,unposted,balance_only}` | Физически удаляется только неиспользованная касса. При наличии черновика, проведённого и отменённого документа удаление блокируется. Отдельно доказана блокировка исключительно нулевой строкой остатка. |
| 14 | `content` · `TestSeedMakesACashDesk` | Без деморежима касс нет. После первого и повторного демосида существует одна «Основная касса» с кодом `К-001`, основной организацией и RUB. |
| 15 | `content` · `TestTradeRunsWithoutAnAddOn`, `TestTradeKeepsTheConfigurationContract`<br>`automotive` · `TestAutomotiveKeepsTheConfigurationContract`, `TestAnAutomotiveTenantHoldsItsBase` | Миграции на свежих базах, совместимость версий, самостоятельная работа `trade` и работа с надстройкой `automotive`. |
| 16 | `frontend/tests` · `money-currency-scale.spec.ts`, 13 сценариев | RUB → JPY, дробная сумма с запретом записи, JPY → RUB, KWD → RUB, восстановление черновика, открытие сохранённого документа, цена строки накладной. Дополнительно N1–N4 и L1 из таблицы замечаний. **Браузерный прогон заблокирован песочницей.** |

## Проверки

### Go и конфигурации

| Команда | Результат и последние строки вывода |
|---|---|
| `go build ./...` | PASS, код 0. Предупреждение `go: writing stat cache: open …tmp: operation not permitted` |
| `go vet ./...` | PASS, код 0, вывод пустой |
| `go vet -tags integration ./...` | PASS, код 0, вывод пустой |
| `go test -short ./internal/architecture/...` | PASS — `ok github.com/alex-bogatiuk/metapus/internal/architecture 1.090s` |
| `go test -short ./configurations/trade/... ./configurations/automotive/...` | PASS — `ok …/customer_order_automotive (cached)`<br>`? …/car_recommendations [no test files]` |
| `golangci-lint run ./configurations/...` | PASS — `0 issues.` |
| `go run ./cmd/http-contracts -check` | PASS — `Verified 491 registered HTTP contracts and schemas of crypto`<br>`Verified 311 registered HTTP contracts and schemas of trade`<br>`Verified 243 registered HTTP contracts and schemas of automotive` |
| `make check-configurations` | PASS — собраны `none`, `crypto`, `trade`, `automotive`. Последняя строка `Verified 243 registered HTTP contracts and schemas of automotive` |

### Интеграционные тесты

```bash
METAPUS_TEST_ADMIN_DSN='postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable' \
  go run ./cmd/integration-test -v ./configurations/trade/... ./configurations/automotive/...
```

**PASS**, код 0. Повторный полный прогон после усиления N5 также прошёл.

```text
--- PASS: TestMoneyAccountsBelongToAnOrganization/invalid_bic (0.00s)
--- PASS: TestMoneyAccountsDeletionPlan/balance_only (0.04s)
ok  github.com/alex-bogatiuk/metapus/configurations/trade/content 53.594s
```

Последние строки полного прогона:

```text
PASS
ok  github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/customer_order_automotive 1.277s
?   github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/car_recommendations [no test files]
```

### Frontend

Команды выполнены из `frontend/`.

| Команда | Результат |
|---|---|
| `npx tsc --noEmit` | PASS, код 0, вывод пустой |
| `npm run lint` | PASS, код 0, последняя строка `> eslint .` |
| `npm run test:unit` | PASS — `255 passed (2.8s)` |
| `npx vitest run` | FAIL при сборе тестов |
| `E2E_CONFIGURATION=trade npx playwright test tests/money-currency-scale.spec.ts` | BLOCKED при запуске Chromium |

**Vitest**

```text
Error: Playwright Test did not expect test() to be called here.
Error: Cannot find package '@/lib/money' imported from …
Test Files  95 failed (95)
Tests       no tests
Duration    9.81s (worker 96%, environment 4%)
```

**Playwright**

```text
Error: browserType.launch: Target page, context or browser has been closed
FATAL:base/apple/mach_port_rendezvous_mac.cc:159
bootstrap_check_in org.chromium.Chromium.MachPortRendezvousServer.…:
Permission denied (1100)
13 failed
```

Все 13 сценариев завершились ошибкой запуска браузера до выполнения тестовых проверок.

Дополнительно изолированно проверил код пересчёта и истории отмены в Node с имитацией React-хуков. Проверки N1–N4 прошли. Эти проверки не подтверждают поведение браузера и отправку HTTP-запросов.

`gofmt -l` для изменённых Go-файлов и `git diff --check` для изменённых компонентов формы — без замечаний.

## Отступления

- **Критерий 16.** Chromium заблокирован песочницей macOS. Запрос на повторный запуск вне песочницы автоматически отклонён с `Rejected("approval request failed")`. Требуется внешний прогон gates.
- **Vitest.** В проекте штатные юнит-тесты используют Playwright Test. Запрошенный запуск Vitest не смог собрать этот набор. Конфигурацию тестового фреймворка и зависимости проекта не менял, поскольку это выходит за список замечаний.
- **Сборка Go.** Песочница запрещает запись вспомогательного stat cache в `~/go/pkg/mod`. Сборка завершилась успешно с кодом 0.
- Отступлений от согласованных решений по N1–N5 и L1–L4 нет.

Чужую правку `cmd/scaffold/register_import_measure_integration_test.go` сохранил. `.agents/` не изменял. Ветку не переключал, коммитов не создавал.

## Вопросы к архитекторам

Нет.