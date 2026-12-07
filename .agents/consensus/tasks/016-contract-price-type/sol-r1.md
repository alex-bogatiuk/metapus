## Сделано

- Добавил полю «Вид цен продажи» модель, проверку и хранение в `cat_contracts__trade`. Договоры учитываются при проверке смены валюты вида цен. [Модель](/Users/alexandrbogatiuk/GolandProjects/metapus/configurations/trade/domain/catalogs/contract_trade/model.go) · [Миграция](/Users/alexandrbogatiuk/GolandProjects/metapus/db/configuration/trade/00001_trade_catalogs.sql)
- Подключил подстановку вида цен договора при создании заказа. При пустом значении договора действует основной вид цен в валюте заказа. Помеченный или иновалютный вид цен договора возвращает 422. [Хуки заказа](/Users/alexandrbogatiuk/GolandProjects/metapus/configurations/trade/content/register.go:76)
- Добавил поддержку нескольких расширений одного справочника или шапки документа. Поднял версии SDK до `5.2.0` и `trade` до `3.1.0`, обновил HTTP-контракты и документацию.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./cmd/scaffold` · `TestTwoExtensionsOfOnePlatformCatalog` | `Build` собирает два расширения разных владельцев. `POST` пишет обе таблицы. Фильтр и поиск по каждому расширению возвращают нужного контрагента из двух. |
| 2 | `./configurations/trade/domain/catalogs/contract_trade` · `TestBeforeWrite/*`, `TestValidate` | Для пустого поля — 0 чтений, для нулевого UUID — 400 с `field=price_type_id`. Проверены `supply`, `sale`, `other`, неизвестный вид цен, помеченный впервые выбранный, изменённый и сохранённый вид цен, несовпадение валют и договор без валюты. Сохранённое значение читается только для помеченного вида цен. |
| 3 | `./configurations/trade/domain/documents/customer_order` · `TestApplyContractPriceType/*` | При создании вид цен берётся из договора. Договор без вида цен оставляет `nil`. Без договора, при явном выборе и при изменении заказа — 0 обращений к порту. Ошибка порта возвращается вызывающему коду. |
| 4 | `./configurations/trade/content` · `TestContractPriceTypeIsServedWithTheContract` | `POST` возвращает 201 и пишет строку расширения. `GET` отдаёт ID и `{id, name, code}` с правом чтения вида цен. Проверены пропуск, `null` и нулевой UUID в `PUT`, фильтры `eq`, `null` и `not_null`, включая договор без строки расширения. `supply` и несовпадение валюты дают 422. После отклонённых изменений поля и версия прежние. Помеченный сохранённый вид цен можно оставить. |
| 5 | `./configurations/trade/content` · `TestContractPriceTypeFillsANewOrder` | Оптовый вид и цена строки сохранены в черновике, при `postImmediately` и для договора `other`. Основной применяется без договора, без строки расширения и при пустом виде цен договора. Проверены явный выбор, смена договора, 422 для помеченного и иновалютного вида цен, а также пустое поле в хуках `PostAndSave` черновика версии 1 и после его проведения через HTTP. |
| 6 | `./configurations/trade/content` · `TestContractPriceTypeLocksCurrency` | Обычный и помеченный договор блокируют смену валюты с 422 и новым текстом. После очистки смена проходит. `pg_blocking_pids` подтверждает ожидание блокировки, после коммита договора — 422. |
| 7 | `./configurations/trade/content` · `TestContractPriceTypeBlocksDeletion` | С реестром из `NewRouter` вид цен получает `blocked`, источник — «Договор», поле — `priceTypeId`. Один `DeleteMarked` удаляет договор, строку расширения и вид цен. |
| 8 | `./configurations/trade/content` · `TestContractPriceTypeFollowsFieldPolicy` | Скрыты ID и представление. `POST` с видом цен и фильтр получают 403. Пропуск и `null` в маскированной форме сохраняют значение. При разрешённом чтении и запрещённой записи смена вида цен получает 403. |
| 9 | `./configurations/trade/content` · `TestContractPriceTypeImport` | XLSX с колонкой «Вид цен продажи» загружается. Строка поставки откатывает предшествующие создание и изменение. Повторный импорт без колонки меняет имя и сохраняет вид цен. |
| 10 | `./internal/architecture` · `TestSDKIsAFacade`, `TestSDKConfigurationsUseOnlyThePublicAPI` · `./pkg/sdk` · `TestCompatible` · `./configurations/trade/content` · `TestTradeKeepsTheConfigurationContract` · `./configurations/automotive/content` · `TestAutomotiveKeepsTheConfigurationContract` | Проверены границы SDK, версии `5.2.0` и `3.1.0`, сборка стека `automotive` с новой версией `trade`. |
| 11 | `frontend/tests/unit/route-extensions.spec.ts` · `trade adds the sales price type to the platform's contract routes` | После слияния `tradeRoutes` с `/catalog/contracts` схемы `POST` и `PUT` принимают пропуск, `null` и UUID, отклоняют невалидную строку. Генератор и сборка всех конфигураций прошли. |

## Проверки

- `go build ./...`, `go vet ./...`, `go vet -tags integration ./...` — прошли.
- Обе команды `go test -short` из спецификации — прошли.
- `golangci-lint run` по пакетам из спецификации — 0 замечаний.
- `go run ./cmd/http-contracts -check` и `make check-configurations` — прошли для всех четырёх конфигураций.
- `npx tsc --noEmit`, `npm run lint`, `npm run test:unit -- tests/unit/route-extensions.spec.ts` — прошли, 8 тестов Playwright.
- Обе команды интеграционных тестов из спецификации — прошли на PostgreSQL, 12 тестов `trade` и 2 теста `scaffold`.
- Цикл миграций `trade` `Up → Down → Up` на свежем тенанте — прошёл.

## Отступления

- Проверку `route-extensions.spec.ts` выполнил штатной командой Playwright. Файл использует `@playwright/test`. Офлайн-запуск Vitest завершился `ENOTCACHED`.
- Для критерия 7 добавил интеграционную фикстуру `sdktest.NewRouter`. Она получает метаданные платформенного роутера через `RouteModule` в рамках публичного SDK. [Фикстура](/Users/alexandrbogatiuk/GolandProjects/metapus/pkg/sdk/sdktest/router.go)
- В проверке смены договора `PUT` передаёт прежний `priceTypeId`. Отдельный запрос подтверждает семантику среза 015: пропуск поля очищает вид цен заказа.

## Вопросы к архитекторам

- Нет.