## Сделано

Реализован срез **025 — кассы, банковские счета и оплаты по договорам**. Критерии 1–15 подтверждены тестами. Для критерия 16 реализация и браузерные тесты готовы, но запуск Chromium заблокирован окружением.

| Пункт спецификации | Реализация |
|---|---|
| 1 | `domain/catalogs/{cash_desk,bank_account}/model.go` — подчинение организации, нормализация реквизитов, неизменность идентифицирующих полей, обработка дублей счёта. |
| 2 | `domain/registers/{cash_funds,bank_funds}/movement.go` — регистры остатков с `NonNegative: true`. |
| 3 | `domain/documents/{cash_receipt,cash_payment,bank_receipt,bank_payment}/model.go` — четыре документа, отдельные серии номеров и перечисления операций. |
| 4–5 | `domain/payments/payments.go`, `infrastructure/storage/postgres/payments_repo/accounts.go`, `content/settlement_parties.go` — общая валидация, подстановка организации, блокировки `FOR SHARE`, повторная проверка при проведении. |
| 6 | `domain/payments/movements.go` — движения денег и взаиморасчётов по всем шести видам операций. |
| 7–8 | `content/money.go`, `content/register.go`, модели документов и справочников — регистрация, FLS движений и RLS по организации. |
| 9 | `db/configuration/trade/00006_trade_money.sql` — десять таблиц, ограничения, индексы, FK и триггеры остатков. |
| 10 | `content/seed.go` — идемпотентное создание основной рублёвой кассы в деморежиме. |
| 11 | Версия `trade` — `5.1.0`, `APIVersion()` — `5.6.0`. Контракты перегенерированы, добавлен раздел «Деньги». Совместимость с `automotive` проверена. |
| 12 | `frontend/components/shared/auto-form.tsx` — точный пересчёт через `BigInt`, очистка непредставимых сумм, ошибка и блокировка сохранения. |

Дополнительно обновлены `docs/trade/README.md` и `docs/automotive/architecture.md`.

Бизнес-логика размещена в базовой конфигурации `trade` по правилу 1 раздела 2 `metapus-architecture`. Использованы декларативные сущности и регистры, доменный порт чтения, PostgreSQL-адаптер и хуки жизненного цикла.

## Критерии приёмки

В таблице `content` означает `./configurations/trade/content`, `payments` — `./configurations/trade/domain/payments`.

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `content` · `TestCustomerPaymentReducesTheDebt` | Расходная на 1000, ПКО на 400, банковское поступление на 700. Долг последовательно 1000 → 600 → −100. Проверены остатки денег, отдельный плательщик, договор и его отсутствие, две организации и валюты. |
| 2 | `content` · `TestPaymentsMoveRegistersByOperation` | Все 12 сочетаний документа и операции. Сравниваются деньги и оба регистра расчётов. Возвраты 300 и 500 при авансе 300 дают соответственно 0 и 200 для покупателя и поставщика. |
| 3 | `content` · `TestPaymentsFollowRepostAndUnpost` | Перепроведение со сменой суммы, кассы, контрагента и договора обнуляет прежнюю комбинацию. Отмена обнуляет новые остатки денег и расчётов. |
| 4 | `content` · `TestMoneyCannotGoNegative` | Отказы при немедленном проведении и проведении черновиков РКО и банковского списания, отмене, уменьшении и переносе ПКО. Снимки документов, движений и остатков совпадают до и после отказов. Из двух конкурентных выдач создана одна. Проверен отрицательный исторический `BalancesAt`. |
| 5 | `content` · `TestPaymentsTakeTheOrganizationFromTheAccount` | ПКО и банковское списание через сервис и четыре HTTP-маршрута. Пропущенная, `null`, нулевая, совпадающая и чужая организация, отсутствующая и другая валюта. Проверена смена кассы между организациями. |
| 6 | `content` · `TestPaymentPartiesAreCheckedAtPosting` | Движок собран через `Trade().Server`. Для четырёх документов проверены неподходящие контрагент, вид и валюта договора при записи и после сохранения черновика. Договор `other` принимается. Пометка кассы, счёта, организации или договора блокирует проведение без новых движений. |
| 7 | `payments` · `TestValidatePayments`, `TestCheckValidatesBeforeReading`; `content` · `TestInvalidPaymentsAreRejectedOnPosting` | Четыре модели, нулевая и отрицательная сумма, нулевые UUID, чужая операция, отсутствие контрагента, договор при `other`. `Validate` и `CanPost` возвращают одинаковую ошибку, счётчик чтений равен нулю. HTTP возвращает 400 до проверки БД, включая сочетание нарушений. Прежнее состояние сохранено. |
| 8 | `payments` · `TestPaymentMovements` | Для каждой операции сравниваются типизированные строки движений, измерения, период, сумма, направление и состав регистров. Повторный вызов даёт те же движения. |
| 9 | `content` · `TestMoneyAccountIdentityIsFixed` | Изменение владельца, валюты, номера и БИК отклоняется с `TRADE_MONEY_ACCOUNT_LOCKED`. Повторное чтение подтверждает прежние значения. Проверены XLSX с `matchByCode`, сохранение остатка, изменение наименования и банка, перепроведение старого документа. |
| 10 | `content` · `TestMoneyAccountsBelongToAnOrganization` | Проверены обязательный владелец, уникальность кода внутри организации, нормализация номера и БИК, ошибочный номер, дубли с БИК и без него, снятие пометки, конкурентное создание, XLSX и каскадная пометка организации. |
| 11 | `content` · `TestPaymentsAreScopedByOrganization` | Профиль организации B видит только её кассы, счета, ПКО и банковские списания. Чтение и изменение ПКО A, создание с кассой A возвращают 403. Создание с кассой B успешно. |
| 12 | `content` · `TestPaymentMovementsFollowFieldPolicy` | Для ПКО и списания со счёта проверено скрытие `amount` в обоих движениях и `counterparty_id` в расчётах. Посторонняя политика сохраняет доступность организации, валюты и денежного счёта. |
| 13 | `content` · `TestMoneyAccountsDeletionPlan` | Проверены неиспользованная касса, черновик, проведённый и отменённый документ. План указывает блокирующую ссылку. Физически удаляется только неиспользованная касса. После отмены подтверждена нулевая строка остатка. |
| 14 | `content` · `TestSeedMakesACashDesk` | Без деморежима касс нет. После первого и повторного демосида существует одна «Основная касса» с кодом `К-001`, основной организацией и RUB. |
| 15 | `content` · `TestTradeRunsWithoutAnAddOn`, `TestTradeKeepsTheConfigurationContract`; `./configurations/automotive/content` · `TestAutomotiveKeepsTheConfigurationContract`, `TestAnAutomotiveTenantHoldsItsBase` | Миграции на свежих базах, отдельный запуск `trade`, сборка стека через `Assemble` с вызовом `CheckStack`, совместимость версий. Полный интеграционный набор обеих конфигураций прошёл. |
| 16 | `frontend/tests` · `money-currency-scale.spec.ts`, 7 сценариев | Реализованы RUB → JPY, дробная сумма с запретом записи, JPY → RUB, KWD → RUB, восстановление черновика, открытие сохранённого ПКО и цена строки приходной накладной. **Браузерное подтверждение отсутствует** — Chromium не запустился. |

## Проверки

| Команда | Результат и последние строки вывода |
|---|---|
| `go build ./...` | ✅ Код выхода 0. Предупреждение записи кеша Go — `operation not permitted`. |
| `go vet ./...` | ✅ Код выхода 0, вывод пуст. |
| `go vet -tags integration ./...` | ✅ Код выхода 0, вывод пуст. |
| `go test -short ./internal/architecture/...` | ✅ `ok .../internal/architecture 1.034s` |
| `go test -short ./configurations/trade/... ./configurations/automotive/...` | ✅ `ok .../automotive/domain/documents/customer_order_automotive (cached)` |
| `golangci-lint run ./configurations/...` | ✅ `0 issues.` |
| `go run ./cmd/http-contracts -check` | ✅ `Verified 311 registered HTTP contracts and schemas of trade` · `Verified 243 registered HTTP contracts and schemas of automotive` |
| `make check-configurations` | ✅ Собраны `none`, `crypto`, `trade`, `automotive`. Последняя строка — `Verified 243 registered HTTP contracts and schemas of automotive`. |
| `cd frontend && npx tsc --noEmit` | ✅ Код выхода 0, вывод пуст. |
| `cd frontend && npm run lint` | ✅ `> eslint .` — код выхода 0. |
| `cd frontend && npm run test:unit` | ✅ `255 passed (1.9s)` |
| `go test -short ./internal/configuration/...` | ✅ `ok .../internal/configuration/none 0.438s` |
| `git diff --check` по затронутым каталогам | ✅ Вывод пуст. |

### Интеграционные тесты

```bash
METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable \
  go run ./cmd/integration-test -v ./configurations/trade/... ./configurations/automotive/...
```

**Успешно, код выхода 0.**

```text
ok  .../configurations/trade/content       59.098s
ok  .../configurations/automotive/content   7.683s
PASS
ok  .../automotive/domain/documents/customer_order_automotive  1.277s
?   .../automotive/domain/registers/car_recommendations  [no test files]
```

В первом полном прогоне существующий `TestPriceTypeImportsQueue/contract_import_before_price_type_import` не дождался блокировки. Отдельный повтор и повторный полный прогон прошли без изменения этого теста.

### Браузерный тест

```bash
cd frontend
E2E_CONFIGURATION=trade npx playwright test tests/money-currency-scale.spec.ts
```

**Не пройден из-за окружения.** Один запуск завершился таймаутом `config.webServer`. При повторе с `WATCHPACK_POLLING=true` на порту 3205 сервер запустился, Playwright обнаружил семь сценариев, но каждый процесс Chromium завершился до исполнения теста.

```text
FATAL:base/apple/mach_port_rendezvous_mac.cc:159
bootstrap_check_in org.chromium.Chromium.MachPortRendezvousServer:
Permission denied (1100)
7 failed
```

Автоматическое согласование запуска вне песочницы отклонило запросы с `Rejected("approval request failed")`.

Дополнительно временным тестом Node проверены десять случаев пересчёта непосредственно на коде формы, включая потерю точности, переполнение, вычисляемые поля и восстановление черновика. Все прошли.

## Отступления

1. **`internal/configuration/http_contracts.go`.** Потребовалась минимальная платформенная правка генерации контрактов. При регистрации подчинённого справочника базы возникала паника `catalog "cash_desk" owner "organization": owner must be a registered catalog`. Генератор теперь разрешает владельцев с учётом нижележащего слоя и выдаёт только собственные контракты конфигурации. SDK не изменялся.
2. **Тесты версий** в `configurations/{trade,automotive}/content/configuration_test.go` обновлены вслед за изменением версий. `automotive.BaseVersion()` сохранена равной `5.0.0`.
3. **`frontend/playwright.config.ts`.** Новый сценарий включён в набор `trade`. Ранее конфигурация выбирала только `functional-options-basis.spec.ts`.
4. **Импорт XLSX.** Существующий контракт передаёт поле ошибки через `column`. Тест проверяет `column: accountNumber`, `code: CONFLICT`, `applied: false` и HTTP 200.
5. **Юнит-тесты документов** объединены в `domain/payments/payments_test.go`. Общие таблицы проверяют все четыре конкретные модели.
6. **Критерий 16** остаётся без подтверждённого браузерного прогона по указанной выше причине.

Чужая правка `cmd/scaffold/register_import_measure_integration_test.go` сохранена. `.agents/` не изменял, ветку не переключал, коммитов не создавал.

## Вопросы к архитекторам

Нет.