## Сделано

| Замечание | Исправление | Проверка |
|---|---|---|
| A1 / L1 | `entityOptionState` различает ожидание и успешный индекс без записи. Список «Криптокорректировки» в меню и палитре использует `crypto_reconciliation:read`. Удалена подстановка контрагента из прежнего теста. | `option-access.spec.ts`, обе ветки `standalone adjustments respect their permission …`, `an unknown generic creation route gives 404 …`, исходный `counterparty validation …`. |
| A2 | Палитра применяет к недавним спискам и формам создания `withEntityPermissions`, `allowed` и проверку опции. Для собственной страницы право берётся из навигации. | `recent lists and drafts require their own permissions …` и обе ветки `standalone adjustments …`. |
| A3 | Сценарий видимости в `crypto` проверяет форму, дерево и строки связей. Добавлен отдельный прогон сборки `trade` для зарегистрированного `customer_order → goods_issue`. | `form, related tree and related list …` и `trade fills and saves a goods issue based on an order with a disabled option`. Последний ждёт GET основания, проверяет значение 7,25, POST со ссылкой на заказ и сохранённую карточку. |
| A4 | `useMetadataStore` хранит ошибку индекса. `OptionCreateGate` показывает «Не удалось загрузить метаданные.» и повторяет `/meta/entities` по кнопке. | `metadata error can retry the index on a standalone creation page` проверяет 500, отсутствие полей и черновика, повтор GET и появление формы в той же странице. |
| A5 | В проверках настроек добавлен независимый переключатель. | `settings toggle …` и `step-up cancellation …` проверяют его доступность до операции, блокировку во время PUT и диалога, восстановление после ответа, отмены и подтверждения. |
| A6 | Добавлены четыре сценария задержки индекса или опций для общей и собственной форм. | `creation waits for … before mounting the form` проверяет скелет, отсутствие полей, запросов источника и записей черновика, затем значение из копии или плашку. |
| A7 | Проверка и загрузка возвращают различимые ошибки строк 3 и 4. | `disabled-option import fixes matchByCode and reports the rejected new row` ждёт строку 4 из ответа загрузки и итог «Файл не загружен». |
| L2 | `search.NewService` проверяет наличие читателя опций при сборке сервиса с привязанными сущностями. | `TestNewServiceRequiresOptionReaderForBoundEntities` проверяет допустимый `nil` без привязок и точный текст паники с привязкой. |

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `tests/unit/option-access.spec.ts` · `only free and enabled entities expose navigation and creation entry points`, `navigation and basis targets require the option and permission independently` | Все шесть состояний. Успешный индекс без записи даёт `free`, загрузка индекса — ожидание, отсутствующая опция в успешном ответе — `disabled`. Списки, создание, копия и основание подчиняются опции. Карточка по ID остаётся. Все сочетания права и опции проверены для команды и цели. |
| 2 | `tests/unit/options-store.spec.ts` | PUT заменяет список и индекс. Второе изменение отклоняется без запроса. При ошибке список сохраняется, при 422 перечитывается. Поздний ответ A сохраняет ожидающую запись B. Повтор после ошибки принимает успешный пустой массив. |
| 3 | `./internal/infrastructure/search` · `TestSearchSkipsDisabledOptions`, `TestNewServiceRequiresOptionReaderForBoundEntities` | Настоящий `readaccess.Service` проверяет и читает только свободную и включённую сущности. При привязке опции читаются один раз, без привязки — ноль. Ошибка чтения останавливает поиск до прав и строк. Сборка с привязкой требует читателя. |
| 4 | `./cmd/scaffold` · `TestFunctionalOptionHidesSearch` | Объект создан при включённой опции. Выключение исключает его ID из поиска, включение возвращает. Превью в обоих состояниях отдаёт карточку читателю и 403 пользователю без права. |
| 5 | `tests/functional-options.spec.ts` · `navigation waits for …`, `standalone adjustments …`, `an unknown generic creation route …`, `recent lists and drafts …`, `creation waits for …`, `metadata error can retry …`, `disabled navigation …`, `non-admin sees …`, `failed options load …`<br>`tests/integrations.spec.ts` · `counterparty validation …` | Оба порядка ответов для навигации и обе задержки для каждой формы. Ожидание и выключение исключают монтаж, запись черновика и запросы источника. Прямой список и карточка читаются, команды создания и копии скрыты на панели, в меню и по Insert/F9. В собственной странице с пустым индексом доступна форма, на неизвестном универсальном маршруте — 404. При обоих состояниях права проверены меню и палитра «Криптокорректировок». Читатель видит недавние список и карточку, создание требует отдельного права. Плашка даёт ссылку администратору. Ошибки 500 опций и метаданных восстанавливаются без перезагрузки. |
| 6 | `tests/functional-options.spec.ts` · `settings toggle …`, `settings report 422 …`, `step-up cancellation …`, `settings hide …` | Раздел доступен по адресу, в боковой колонке и мобильном селекторе. Прямые зависимости проверены в обе стороны. Во время PUT и step-up блокируется в том числе независимая опция. Ответ обновляет раскрытую навигацию и формы, восстановленный черновик сохраняет ввод. При 422 есть тост и GET. Отмена сохраняет значение, подтверждение применяет ответ. Ошибка GET даёт повтор, пустой ответ убирает раздел. |
| 7 | `tests/functional-options.spec.ts` · `form, related tree and related list …`<br>`tests/functional-options-basis.spec.ts` · `trade fills and saves a goods issue based on an order with a disabled option`<br>`./cmd/scaffold` · `TestFunctionalOptionGatesCreation` | Выключенная и разрешённая цели рядом проверены в форме, узле и строке связей. На настоящем контракте `trade` браузер получает основание, показывает 7,25, сохраняет его вместе с `basisType`, `basisId` и `customerOrderId` и открывает сохранённый ID. PostgreSQL отдельно проверяет заполнение из существующего документа выключенной опции. |
| 8 | `tests/functional-options.spec.ts` · `disabled-option import …` | Предпросмотр доступен, пояснение видимо, `matchByCode` зафиксирован и передаётся обеим операциям. «Проверить» показывает строку 3, «Загрузить» показывает строку 4 и «Файл не загружен». |
| 9 | `tests/unit/configuration-boundary.spec.ts` и `./internal/architecture/...` | Проверены импорты платформы и границы сборки конфигураций на фронтенде и в Go. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/... ./internal/infrastructure/search/... ./internal/domain/options/... ./internal/infrastructure/http/v1/...` — прошёл.
- `golangci-lint run ./internal/... ./cmd/scaffold/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — прошёл для всех четырёх сборок.
- `make check-configurations` — собраны none, crypto, trade и automotive.
- `cd frontend && npm run test:unit && npx tsc --noEmit && npm run lint` — 249 тестов, TypeScript и ESLint прошли.
- `E2E_FRONTEND_PORT=3199 npx playwright test tests/functional-options.spec.ts` — 20 сценариев `crypto` прошли в контейнере Chromium. Там же прошёл исходный `counterparty validation …` из `tests/integrations.spec.ts`.
- `E2E_CONFIGURATION=trade E2E_FRONTEND_PORT=3199 npx playwright test tests/functional-options-basis.spec.ts` — сценарий заполнения и сохранения прошёл в контейнере Chromium.
- `go run ./cmd/integration-test -run '^TestFunctionalOption.*$' ./cmd/scaffold/` — три теста прошли на одноразовом PostgreSQL 17.
- `git -c core.whitespace=cr-at-eol diff --check` — прошёл.

## Отступления

- Браузерный сценарий A3 запускается отдельно с `E2E_CONFIGURATION=trade`, чтобы Next.js зарегистрировал настоящий контракт `based-on`. Штатная команда из файла `e2e` запускает сценарии `crypto`.
- Браузерные проверки выполнены в контейнере Playwright из-за ограничения на запуск локального Chromium в изоляции macOS.
- Политика файловой системы отклонила запись в `.agents/consensus/tasks/020-options-frontend/sol-r2.md`. Отчёт сохранён в рабочем каталоге.

## Вопросы к архитекторам

- Нет.
