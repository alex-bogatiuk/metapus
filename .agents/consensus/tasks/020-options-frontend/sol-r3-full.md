## Сделано

| Замечание | Исправление | Проверка |
|---|---|---|
| A8 | `components/shared/load-error.tsx` содержит общую плашку и повтор загрузки индекса. Её используют `OptionCreateGate` и четыре универсальных маршрута каталогов и документов, когда адрес требует метаданных. | `metadata retry opens the original route … after an index error` проходит на списке и карточке валюты, списке и карточке инвойса. Первый GET индекса возвращает 500, до нажатия кнопки запрос данных страницы отсутствует. После второго GET отображаются данные по исходному URL. За весь сценарий отправлен один запрос HTML-документа. |
| A9 | `components/layout/app-sidebar.tsx` строит ссылку для пункта без явного URL только по найденной сущности. | `standalone adjustments respect their permission with empty metadata and options` проверяет обе ветки права. «Криптокорректировки» с явным URL видны при выданном праве, ссылки `/catalogs/crypto_invoices` в меню нет. |
| A10 | `lib/navigation-access.ts` применяет право зарегистрированной команды по точному пути без query и конечного слеша для любого префикса. | `recent wallet fundings use the registered path permission` проверяет журнал и недавний URL с query и слешем с `crypto_receipt:read` и без него. В обеих ветках недавняя карточка валюты по ID открывается с данными. `navigation-access.spec.ts` проверяет `system:admin` для `/settings` и варианта со слешем и query. Другой путь и карточка по ID остаются без унаследованного права. |

Обновлены разделы о навигации и восстановлении загрузки в `docs/systems/configuration-layers.md` и `docs/systems/command-palette.md`.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `frontend/tests/unit/option-access.spec.ts` · `only free and enabled entities expose navigation and creation entry points`, `navigation and basis targets require the option and permission independently`<br>`frontend/tests/unit/navigation-access.spec.ts` · `palette entries inherit permissions from the entity or the exact registered path`<br>`frontend/tests/functional-options.spec.ts` · `standalone adjustments …`, `recent wallet fundings …` | Все шесть состояний, включая ожидание индекса, успешный индекс без сущности и отсутствующий ключ опции. Списки, создание, копия и основание подчиняются опции. Карточка по ID остаётся. Независимость права и опции проверена для команд и целей. Пустой индекс сохраняет собственную страницу с правом и убирает пункт без сущности и URL. Право журнала применяется к нормализованному пути недавней ссылки. |
| 2 | `frontend/tests/unit/options-store.spec.ts` | Ответ PUT заменяет список и индекс. Вторая операция отклоняется без запроса. При ошибке список сохраняется, при 422 перечитывается. Поздний ответ тенанта A сохраняет список и ожидающую запись B. Повтор после ошибки принимает успешный пустой массив. |
| 3 | `./internal/infrastructure/search` · `TestSearchSkipsDisabledOptions`, `TestNewServiceRequiresOptionReaderForBoundEntities` | С настоящим `readaccess.Service` проверяются и читаются только свободный и включённый типы. При привязке опции читаются один раз, без привязки — ноль. Ошибка останавливает поиск до прав и строк. Сборка с привязкой требует читателя. |
| 4 | `./cmd/scaffold` · `TestFunctionalOptionHidesSearch` | PostgreSQL, метаданные объявленной модели и общий сервис опций. Объект создан при включённой опции. Выключение исключает его ID из поиска, включение возвращает. Превью в обоих состояниях отдаёт карточку читателю и 403 пользователю без права. |
| 5 | `frontend/tests/functional-options.spec.ts` · `navigation waits for …`, `standalone adjustments …`, `recent lists and drafts …`, `recent wallet fundings …`, `creation waits for …`, `metadata error can retry …`, `metadata retry opens …`, `disabled navigation …`, `an unknown generic creation route …`, `non-admin sees …`, `failed options load …`<br>`frontend/tests/integrations.spec.ts` · `counterparty validation …` | Оба порядка ответов для навигации и обе задержки для каждой формы. Ожидание и выключение исключают монтаж, запись черновика и запросы источника. Прямой список и карточка читаются, команды создания и копии скрыты на панели, в меню и по Insert/F9. Собственная форма открывается с пустым индексом, неизвестный универсальный маршрут даёт 404. При обоих состояниях права проверены меню и палитра «Криптокорректировок» и недавний журнал пополнений. Недавние список и карточка доступны читателю, создание требует отдельного права. Плашка даёт ссылку администратору. Повтор после 500 опций открывает форму. Повтор после 500 индекса без перезагрузки открывает собственную форму, два списка и две карточки по исходным адресам. |
| 6 | `frontend/tests/functional-options.spec.ts` · `settings toggle …`, `settings report 422 …`, `step-up cancellation …`, `settings hide …` | Прямой адрес, боковая колонка и мобильный селектор. Проверены зависимости в обе стороны, независимый переключатель во время PUT и step-up, обновление раскрытой навигации, сохранение черновика, тост и GET после 422, отмена и подтверждение step-up, ошибка списка и пустой ответ. |
| 7 | `frontend/tests/functional-options.spec.ts` · `form, related tree and related list …`<br>`frontend/tests/functional-options-basis.spec.ts` · `trade fills and saves a goods issue based on an order with a disabled option`<br>`./cmd/scaffold` · `TestFunctionalOptionGatesCreation` | Рядом проверены выключенная и разрешённая цели в форме, узле и строке связей. Браузер `trade` получает основание, показывает 7,25, передаёт количество и ссылку на заказ при сохранении и открывает сохранённый ID. PostgreSQL проверяет заполнение из существующего документа выключенной опции. |
| 8 | `frontend/tests/functional-options.spec.ts` · `disabled-option import …` | Предпросмотр доступен, пояснение видимо, `matchByCode` зафиксирован и передаётся обеим операциям. Проверка показывает ошибку строки 3, загрузка — строки 4 и итог «Файл не загружен». |
| 9 | `frontend/tests/unit/configuration-boundary.spec.ts` и `./internal/architecture/...` | Проверены импорты платформы и границы сборки конфигураций на фронтенде и в Go. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/... ./internal/infrastructure/search/... ./internal/domain/options/... ./internal/infrastructure/http/v1/...` — прошёл.
- `golangci-lint run ./internal/... ./cmd/scaffold/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — контракты всех четырёх сборок совпали.
- `make check-configurations` — собраны none, crypto, trade и automotive.
- `cd frontend && npm run test:unit && npx tsc --noEmit && npm run lint` — 249 тестов, TypeScript и ESLint прошли.
- `E2E_FRONTEND_PORT=3199 npx playwright test tests/functional-options.spec.ts` — 26 сценариев `crypto` прошли в контейнере Chromium. Тем же прогоном проверен исходный тест контрагента из `tests/integrations.spec.ts`, всего 27.
- `E2E_CONFIGURATION=trade E2E_FRONTEND_PORT=3199 npx playwright test tests/functional-options-basis.spec.ts` — сценарий заполнения и сохранения прошёл в контейнере Chromium.
- `go run ./cmd/integration-test -run '^TestFunctionalOption.*$' ./cmd/scaffold/` — три теста прошли на одноразовом PostgreSQL 17.
- `git -c core.whitespace=cr-at-eol diff --check` — прошёл.

## Отступления

- Браузерные проверки выполнены в контейнере Playwright из-за ограничения на запуск локального Chromium в изоляции macOS.
- Политика файловой системы отклонила запись в `.agents/consensus/tasks/020-options-frontend/sol-r3.md`. Отчёт сохранён в рабочем каталоге.

## Вопросы к архитекторам

- Нет.
