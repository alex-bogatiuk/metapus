## Сделано

Исправлены все замечания, принятые к доработке во втором цикле. Изменены четыре файла фронтенда. Go-код не менялся.

В `frontend/tests/money-currency-scale.spec.ts` сохранены 13 существующих сценариев, добавлено семь новых. Всего 20 сценариев.

**Статус проверки:** TypeScript, ESLint и 255 штатных тестов прошли. Браузерный прогон заблокирован песочницей.

### Замечания ревью

| # | Что изменено | Тест и ключевая проверка |
|---|---|---|
| N1 | `table-part-editor.tsx` — история и состояние редактирования сбрасываются при изменении идентификатора валюты и масштаба. Обработчик «Вернуть» проверяет принадлежность действия текущей истории. | `deleting the last line then choosing a pending currency invalidates every undo path` — удаление единственной строки, задержка разрешения JPY, проверка кнопки отмены, Ctrl+Z и уведомления. В PUT ожидается `goods: []`. |
| N2 | `auto-form.tsx` — выбор валюты заблокирован во время записи. Дополнительная проверка в обработчике изменения исключает изменение валюты через уже открытый элемент управления. | `first save locks currency until the receipt moves to its saved tab` — задержанный POST с `amount: "10000"`, недоступность выбора валюты, переход в сохранённую карточку, смена RUB → JPY и PUT с `amount: "100"`. |
| N3 | `table-part-editor.tsx` — ожидающая вставка привязана к ревизии данных редактора. После асинхронного поиска проверяется актуальность строк, валюты, масштаба и доступности редактирования. Устаревший результат отменяется с уведомлением. | `paste cancels when currency change during item lookup`, `paste cancels when rows change during item lookup` — задержанный поиск номенклатуры, смена валюты либо правка существующей строки. Проверяются уведомление, отсутствие вставленной строки и обе суммы исходной строки в PUT. |
| N4 | `auto-form.tsx` — при неизвестном масштабе выбор валюты доступен для документа без заполненных денежных значений. При повторном выборе целевой валюты сохраняется исходный масштаб ожидающего пересчёта. Денежные поля остаются заблокированными до получения масштаба. | `a new receipt can select JPY without a base currency` — пустой результат поиска базовой валюты, выбор JPY, POST с `amount: "100"`. |
| N6 | `money-currency-scale.spec.ts` — в метаданные накладной добавлено `amount`. Проверяются обе суммы строки, запрет отправки непредставимой суммы и результат сохранения восстановленного и открытого ПКО. | `a fractional line amount blocks JPY save until corrected` — при сумме 125,50 RUB переход на JPY очищает сумму, запрос отсутствует. После исправления PUT содержит `price: "125"` и `amount: "126"`. Усилены существующие сценарии накладной и ПКО. |
| L5 | `auto-form.tsx` — пользователь может уйти с валюты, масштаб которой не загрузился, сохранив исходную единицу пересчёта. | `replacing unavailable KWD with RUB keeps the original JPY scale` — сохранённые 123 JPY → недоступная KWD → RUB. На экране ожидается 123,00, в PUT — `amount: "12300"`. |
| L6 | `useDocumentCurrency.ts` — комментарий описывает возвращаемый объект, поле валюты, разрешённую единицу, состояние загрузки и повторный запрос. | Проверено чтением кода. Изменение комментария не требует отдельного исполняемого теста. |

N5 оставлено без изменения согласно решению архитекторов в `review-r2.md`.

## Критерии приёмки

Критерии 1–15 подтверждены предыдущими gates и интеграционными прогонами. В этом цикле их реализация и тесты не изменялись.

Сокращения пакетов:

- `content` — `./configurations/trade/content`
- `payments` — `./configurations/trade/domain/payments`
- `automotive` — `./configurations/automotive/content`

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `content` · `TestCustomerPaymentReducesTheDebt` | Долг покупателя 1000 → 600 → −100 после кассового и банковского поступлений. Проверены плательщик, договор, отсутствие договора и разделение организаций. |
| 2 | `content` · `TestPaymentsMoveRegistersByOperation` | Все 12 сочетаний документа и операции, денежные регистры и взаиморасчёты, возвраты в пределах аванса и сверх него. |
| 3 | `content` · `TestPaymentsFollowRepostAndUnpost` | Перепроведение со сменой реквизитов и суммы обнуляет прежнюю комбинацию. Отмена проведения обнуляет новые остатки. |
| 4 | `content` · `TestMoneyCannotGoNegative` | Немедленное проведение, проведение черновиков, отмена и изменение поступления, конкурентное списание. При отказах состояние документов, движений и остатков сохраняется. |
| 5 | `content` · `TestPaymentsTakeTheOrganizationFromTheAccount` | Пропущенная, `null`, нулевая, совпадающая и чужая организация, отсутствующая и другая валюта. Проверены запись и перепроведение. |
| 6 | `content` · `TestPaymentPartiesAreCheckedAtPosting` | Для четырёх документов проверены контрагент, вид и валюта договора при записи и после сохранения черновика, включая договор `other`. |
| 7 | `payments` · `TestValidatePayments`, `TestCheckValidatesBeforeReading`<br>`content` · `TestInvalidPaymentsAreRejectedOnPosting` | Четыре модели, неположительные суммы, нулевые UUID, чужие операции, обязательность контрагента и допустимость договора. |
| 8 | `payments` · `TestPaymentMovements` | Типизированные движения всех операций, измерения, сумма, направление, регистры, период документа и повторяемость результата. |
| 9 | `content` · `TestMoneyAccountIdentityIsFixed` | Неизменность владельца, валюты, номера и БИК. Проверены повторное чтение, импорт, остаток и допустимые изменения. |
| 10 | `content` · `TestMoneyAccountsBelongToAnOrganization` | Обязательный владелец, уникальность кода внутри организации, нормализация и проверка номера и БИК, дубли, конкурентное создание и импорт. |
| 11 | `content` · `TestPaymentsAreScopedByOrganization` | Изоляция организаций в списках, чтении, изменении и создании документов. |
| 12 | `content` · `TestPaymentMovementsFollowFieldPolicy` | Скрытие суммы и контрагента в движениях согласно FLS, сохранение доступности остальных измерений. |
| 13 | `content` · `TestMoneyAccountsDeletionPlan/{unused,draft,posted,unposted,balance_only}` | Удаляется только неиспользованная касса. Отдельно доказана блокировка исключительно нулевой строкой остатка. |
| 14 | `content` · `TestSeedMakesACashDesk` | Без деморежима касс нет. Первый и повторный демосид оставляют одну основную рублёвую кассу. |
| 15 | `content` · `TestTradeRunsWithoutAnAddOn`, `TestTradeKeepsTheConfigurationContract`<br>`automotive` · `TestAutomotiveKeepsTheConfigurationContract`, `TestAnAutomotiveTenantHoldsItsBase` | Миграции на свежих базах, совместимость версий, самостоятельная работа базы и работа с надстройкой. |
| 16 | `frontend/tests` · `money-currency-scale.spec.ts`, 20 сценариев | Пересчёт RUB, JPY и KWD, непредставимые суммы, восстановление и открытие документов, сохранение цены и суммы строк, отложенная загрузка валюты, история отмены, первая запись, асинхронная вставка, отсутствие базовой валюты и замена недоступной целевой валюты. **Требуется внешний браузерный прогон.** |

## Проверки

Все команды выполнены из `frontend/`.

### `npx tsc --noEmit`

**PASS**, код 0. Вывод пустой.

### `npm run lint`

**PASS**, код 0. Ошибок и предупреждений нет.

```text
configuration trade: 1 files in app/

> metapus-ui@0.1.0 lint
> eslint .
```

### `npm run test:unit`

**PASS**, код 0.

```text
✓ 255 tests/unit/widget-registry.spec.ts:11:5 › widget registry validates configs before rendering and before publishing changes (7ms)

255 passed (1.7s)
```

### `E2E_CONFIGURATION=trade npx playwright test tests/money-currency-scale.spec.ts`

**BLOCKED**, код 1. Все 20 сценариев остановились на запуске Chromium.

```text
Error: browserType.launch: Target page, context or browser has been closed
FATAL:base/apple/mach_port_rendezvous_mac.cc:159
bootstrap_check_in org.chromium.Chromium.MachPortRendezvousServer.14713:
Permission denied (1100)

20 failed
```

Повторный запуск вне песочницы отклонён механизмом автоматического согласования с `Rejected("approval request failed")`.

### Дополнительная проверка логики

Без изменения файлов проекта выполнил фрагменты реализации в Node с имитацией React-хуков.

```text
N2: locked while saving, conversion allowed after save
N4/L5: empty, unknown source, unresolved target and subsequent RUB OK
N6: both fields converted, fractional amount blocks save
N1: history and edit cleared while pending, old toast cannot undo a new action
N3: row replacement, currency selection and scale change all canceled delayed paste
```

`git diff --check` для изменённых отслеживаемых файлов — PASS.

## Отступления

- Браузерное подтверждение критерия 16 недоступно из-за ограничений песочницы macOS. Требуется прогон внешними gates. Изолированные проверки Node не подтверждают работу интерфейса и фактическую отправку HTTP-запросов.
- Для N2 выбран согласованный вариант блокировки валюты на время записи.
- Для N3 выбран согласованный вариант отмены устаревшей вставки с уведомлением.
- Go-код не изменялся. Повторные проверки Go и интеграционные тесты в этом цикле не запускались согласно заданию.
- Vitest не запускался.

Чужую правку `cmd/scaffold/register_import_measure_integration_test.go` не трогал. `.agents/` не изменял. Ветку не переключал, коммитов не создавал.

## Вопросы к архитекторам

Нет.