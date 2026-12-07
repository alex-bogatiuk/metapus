# 016 — Вид цен по договору

> План: `docs/automotive/architecture.md#7-этапы`, этап 2 «База `trade` — MVP», пункт «виды цен» (вторая часть, выделенная из 015) · Статус: agreed (раунд 1, `design-discussion.md`)

## Зачем
После 015 новый заказ получает основной вид цен своей валюты. У оптового покупателя или СТО-партнёра свой прайс, и менеджер выбирает его в каждом заказе вручную. В УНФ вид цен — реквизит договора (`ДоговорыКонтрагентов.ВидЦен`): заказ по договору сам получает цены этого прайса. Срез добавляет вид цен продажи к договору и подставляет его в новый заказ раньше основного.

Договор — справочник платформы (`internal/domain/catalogs/contract`). Базе `trade` нельзя менять `cat_contracts`. Поэтому реквизит добавляется механизмом расширения (`registry.Extend`, этап B, срез 1) в таблицу слоя `cat_contracts__trade`. Платформа поддерживает расширение своих справочников (`TestPlatformCatalogExtensionIsServedWithTheCatalog`). Не хватает модели договора в `pkg/sdk`. Ещё нужно починить второе расширение одного справочника (N1): после 016 база занимает первое расширение договора, и надстройка или клиентский модуль не должны падать при старте со вторым.

## Что входит
1. **Платформа: несколько расширений одного справочника или документа** (N1). `catalog_repo.ExtendedRepository[T]` и `document_repo.ExtendedRepository[T]` реализуют `RegisterExtensionTable` и передают таблицу внутреннему репозиторию. Тогда `NewExtendedRepository` оборачивает уже обёрнутый репозиторий, а фильтры и поиск списка видят колонки всех расширений. Сейчас второе расширение паникует «does not embed BaseCatalogRepo».
2. **Алиас модели договора в SDK.** Новый пакет `pkg/sdk/catalogs/contract` (по образцу `pkg/sdk/registers/exchange_rate`): `Contract = core.Contract`, `ContractType = core.ContractType` (имя 1:1, N7), константы `TypeSupply`, `TypeSale`, `TypeOther`. Переменной `Definition` нет: определение даёт `Contract{}.EntityDefinition()`. `sdk.APIVersion` — `5.2.0`, `pkg/sdk/sdk_test.go`, `docs/sdk/CHANGELOG.md`, таблица пакетов в `docs/sdk/README.md`. `trade.APIVersion()` — `5.2.0`, его тест — тоже; `automotive` остаётся на `5.0.0`.
3. **Расширение договора базой `trade`.** Пакет `configurations/trade/domain/catalogs/contract_trade`:
   - модель `ContractTrade` с полем `PriceTypeID *id.ID`: `db:"price_type_id" json:"priceTypeId,omitempty" meta:"label:Вид цен продажи,ref:price_type"`. Имя совпадает с `customer_order.price_type_id`: заказ получает значение договора в поле с тем же именем (N8). Будущий вид цен закупки — отдельное поле `purchase_price_type_id`;
   - метод `Validate(ctx)` отклоняет `id.Nil()` (400, `field: price_type_id`). Механизм вызывает его перед `OnWrite`;
   - узкий порт `Reader` с методом `ContractPriceType(ctx, contractID) (*id.ID, error)`: сохранённый вид цен договора или `nil`, если строки нет или поле пусто. Таблицей `cat_contracts__trade` владеет `contract_trade`, поэтому порт объявлен здесь, а не в `price_type.Reader` (N3). Реализация — `infrastructure/storage/postgres/contract_trade_repo`;
   - коды ошибок пакета: `TRADE_CONTRACT_PRICE_TYPE_FOR_SUPPLY`.

   В `content` объявляется `ContractExtension = registry.Extend[contract.Contract, contract_trade.ContractTrade](Name, "Продажи").OnWrite(contract_trade.BeforeWrite(priceTypes, contracts))` и регистрируется `reg.RegisterExtension`.
4. **Проверка при записи договора** (`BeforeWrite`, в транзакции записи договора, после проверок самого договора):
   - вид цен пуст — ничего не проверяется;
   - договор с поставщиком (`TypeSupply`) — 422 `TRADE_CONTRACT_PRICE_TYPE_FOR_SUPPLY` «Вид цен продажи нельзя указать в договоре с поставщиком». В договорах `sale` и `other` разрешён, как в `settlement_parties.CheckContract` (N8);
   - вид цен читается `price_type.Reader.Get` (`FOR SHARE`). Не найден — 422 `TRADE_UNKNOWN_PRICE_TYPE`;
   - вид цен помечен: сохранённое значение читается `contracts.ContractPriceType` (только в этом случае, N3). Если вид цен новый — 422 `TRADE_INVALID_PRICE_TYPE`;
   - у договора задана валюта, и она не совпадает с валютой вида цен — 422 `TRADE_PRICE_TYPE_CURRENCY_MISMATCH`. Без валюты договора вид цен допустим в любой валюте.

   `OnWrite` выполняется при каждой записи договора, в том числе при импорте и при записи без поля `priceTypeId` (механизм подставляет сохранённое значение). Поэтому смена валюты или типа договора тоже проверяется, а ошибка откатывает договор.
5. **Подстановка в новый заказ.** Новая функция `customer_order.ApplyContractPriceType(ctx, contracts contract_trade.Reader, order, creating bool) error`. Она только заполняет поле: при создании, пустом виде цен и указанном договоре берёт `ContractPriceType`. Регистрация (`content/register.go`) вызывает её в хуке заказа перед `customer_order.BeforeSave`. Сигнатура `BeforeSave` и `price_type.Reader` не меняются, поэтому версия базы минорная (N3). Дальше работает `ApplyPriceType` из 015:
   - вид цен заполнен из договора — проверяется как выбранный: помечен → 422 `TRADE_INVALID_PRICE_TYPE`, другая валюта → 422 `TRADE_PRICE_TYPE_CURRENCY_MISMATCH`, не найден → 422 `TRADE_UNKNOWN_PRICE_TYPE`. Вид цен договора не заменяется молча основным (N2): пользователь указывает вид цен в заказе или исправляет договор;
   - у договора вида цен нет или договора нет — подставляется основной в валюте заказа, как в 015;
   - явный вид цен в заказе договор не трогает; при изменении заказа ничего не подставляется, смена договора вид цен не меняет.

   Ошибки `ContractPriceType` возвращаются наверх. `ContractPriceType` читает `cat_contracts__trade` без блокировки. Это корректно, потому что хук `configureSettlementHooks` зарегистрирован раньше и держит `FOR SHARE` на строке договора, а репозиторий договора пишет `cat_contracts` раньше `cat_contracts__trade` (N6). Порядок регистрации хуков фиксируется комментарием в `register.go`.
6. **Неизменность валюты вида цен** учитывает договоры: `price_type_repo.Reader.Referenced` проверяет и `cat_contracts__trade`, включая строки помеченных договоров. Текст `TRADE_PRICE_TYPE_CURRENCY_LOCKED`: «… по нему уже есть цены, заказы или договоры …» (N6). Гонку «запись договора ↔ смена валюты вида цен» закрывает `FOR SHARE` в `BeforeWrite` против `FOR UPDATE` в `price_type.BeforeSave`. Трёхсторонняя гонка «создание заказа ↔ запись договора ↔ запись вида цен» проверена опытом без взаимоблокировки (`design-discussion.md`).
7. **Миграция базы `trade`** — в файле-владельце `00001_trade_catalogs.sql`, после `cat_price_types`: `cat_contracts__trade (id UUID PRIMARY KEY REFERENCES cat_contracts(id) ON DELETE CASCADE, price_type_id UUID REFERENCES cat_price_types(id))`, индекс `(price_type_id) WHERE price_type_id IS NOT NULL`. В `Down` — `DROP TABLE cat_contracts__trade` до `DROP TABLE cat_price_types`.
8. **Версия базы — `3.1.0`**: добавлены пакет `contract_trade`, функция `ApplyContractPriceType` и метод конкретного репозитория. `automotive.BaseVersion()` `3.0.0` совместима.
9. **Контракты HTTP и фронтенд.** `go run ./cmd/http-contracts` пишет `ContractTradeRequest`/`Response` во фронтенд-файлы `trade` с `extends: true`. `registerHTTPRoutes` вливает их в маршрут платформы `/catalog/contracts`. Проверка слияния — кейс в `frontend/tests/unit/route-extensions.spec.ts` (N5). Ручного кода фронтенда нет.

## Что не входит
- Вид цен у контрагента без договора: заказ без договора получает основной.
- Перезаполнение вида цен при смене договора в существующем заказе и подсказка формы: подстановка только на сервере при создании.
- Вид цен закупки (`purchase_price_type_id`) и закупочные цены.
- Перенос вида цен в расходную накладную (`FromCustomerOrder`) — вместе с точкой замены «расчёт цены строки».
- Поля расширений в отчётах. Компилятор отчётов отклоняет поля расширений (`reporting/compiler/resolver.go`), а скрытый дефект `discovery.go` (узел поля расширения в дереве) — отдельная правка платформы (N4).
- Сортировка списка по колонке расширения и фильтры через точку: механизм их не поддерживает (`configuration-layers.md`).
- Взаимоблокировка при встречном переносе валют двух основных видов цен (N1 ревью 015).

## Решения
- **Механизм расширения, а не колонка в `cat_contracts`.** Конфигурация не меняет таблиц платформы (`configuration_storage_test.go`, skill §4). Расширение даёт форму, список, фильтры, импорт и FLS без кода.
- **Владелец расширения — база.** Механизм проверяет только имя слоя и пересечения полей. Второе расширение того же справочника (надстройка, клиентский модуль) начинает работать после п. 1, а пересечение json-имён останавливает запуск.
- **Порт договора — в `contract_trade`, подстановка — отдельной функцией** (N3). Отвергнуто: метод в `price_type.Reader` и `BeforeSave(…, contracts)`. Оба ломают API базы (мажорная `4.0.0`) и смешивают домены: таблицей договоров владеет `contract_trade`.
- **Вид цен договора не подменяется основным** (N2). Помеченный или иновалютный прайс договора — ошибка, которую пользователь видит. Если молча подставить «Розничную», VIP-клиент получит заказ по рознице. Так поступают УНФ, УТ 11, ERPNext и SAP SD: назначенный клиенту прайс не заменяется автоматически.
- **Договоры `sale` и `other`** — те же виды, по которым заказ ведёт расчёты с покупателем (`CheckContract`).
- **Алиас `ContractType` без переименования** — правило фасада 1:1 (`docs/sdk/README.md`).

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции трёх историй (`db/migrations/README.md`), существующие данные и объекты без новых строк | История базы `trade`, файл-владелец `00001` (до релиза). `cat_contracts__trade` ссылается на таблицу платформы — так можно. Договор без строки расширения читается с пустым видом цен (нулевое значение механизма), фильтр `isNull` находит и его. Платформенные миграции не меняются |
| HTTP API: тела запросов и ответов, пропуск поля / `null` / пустое значение, сгенерированные контракты фронта (`http-contracts`) | `priceTypeId` в теле договора: пропуск при обновлении сохраняет значение, `null` очищает, нулевой UUID — 400. Ответ несёт представление `priceType {id, name, code}`, видимое с правом `catalog:price_type:read` (механизм среза 3). Контракты `ContractTrade*` — в файлах `trade` с `extends: true`. Изменение платформы (п. 1) контрактов не меняет |
| Формы и списки фронта: отображение, очистка значения, черновики форм | Форма договора платформы показывает группу «Продажи» с полем «Вид цен продажи». В конфигурациях без `trade` (`none`, `crypto`) поля нет. Выгрузка списка (`export-list`) включает колонку расширения |
| Права: роли, FLS (политики полей), RLS (`auth-security.md`) | FLS договора распространяется на поле расширения: скрытое — не отдаётся, запись с ним — 403, маскированная форма сохраняет значение, фильтр по скрытому — 403. RLS договора не меняется |
| Фильтры, поиск в списке, `isNull`/`isNotNull` (`filtering.md`) | Фильтр по колонке **`price_type_id`** (HTTP принимает snake case, фронтенд переводит сам; N4), `isNull`/`isNotNull` — через таблицу расширения. Поиска и сортировки по колонке нет |
| Поиск ссылок и связанные документы (`related-documents.md`) | Ссылка из `cat_contracts__trade` находится по метаданным расширения (`FieldDef.Extension`), источник — «Договор», поле `priceTypeId`. Метаданные расширений собирает `v1.NewRouter` (`appendExtensionMetadata`). Тест берёт реестр из него, а не из `BuildReadRegistry`, который их не добавляет (N4) |
| Удаление помеченных: план удаления, блокировки, циклы ссылок (`marked-deletion.md`) | Вид цен, указанный в договоре, — `blocked`. Помеченные договор и вид цен удаляются одним вызовом: строка расширения удаляется до договора, затем вид цен. Прямое удаление договора удаляет строку расширения (`ON DELETE CASCADE`) |
| Загрузка и выгрузка XLSX (`data-import.md`) | Импорт договоров принимает колонку «Вид цен продажи», `OnWrite` выполняется для каждой строки. Ошибка (договор поставщика, другая валюта) откатывает файл. Обновление без колонки сохраняет значение |
| Проведение, перепроведение, отмена проведения, регистры (`posting-engine.md`) | Не затрагивает: договор не проводится, движения заказа не меняются |
| Хуки, outbox, автоматизации, уведомления (`automation-engine.md`, `realtime-notifications.md`) | `OnWrite` расширения в транзакции договора, outbox нет. Хук платформы `OnAfterUpdate` договора (сброс кэша валюты) не меняется. Порядок хуков заказа: `configureSettlementHooks` → `ApplyContractPriceType` → `BeforeSave` |
| Отчёты и дерево полей (`reporting-system.md`) | Поле расширения в отчётах недоступно: компилятор отклоняет поля расширений (N4). Срез это не меняет, см. «Что не входит» |
| Печатные формы (`printing-system.md`) | Не затрагивает: печатных форм договора нет |
| Транзакции и конкурентная запись: версия объекта, блокировки (`transactions.md`) | Строка расширения пишется в транзакции договора под его оптимистической версией. Вид цен: `FOR SHARE` в `BeforeWrite` и `ApplyPriceType`, `FOR UPDATE` в хуке вида цен. Трёхсторонняя гонка проверена опытом |
| Многоарендность (`multi-tenancy.md`) | Не затрагивает: таблица в базе тенанта |
| `pkg/sdk`: публичный API и его версия | Новый пакет алиасов `catalogs/contract`, `APIVersion` `5.2.0`. `trade` объявляет `5.2.0` |

## Файлы
| Файл | Что |
|---|---|
| `internal/infrastructure/storage/postgres/catalog_repo/extension.go`, `document_repo/extension.go` | изменить: `RegisterExtensionTable` у `ExtendedRepository` |
| `cmd/scaffold/extension_integration_test.go` | изменить: тест двух расширений одного справочника |
| `pkg/sdk/catalogs/contract/contract.go` | новый: алиасы |
| `pkg/sdk/sdk.go`, `pkg/sdk/sdk_test.go`, `docs/sdk/CHANGELOG.md`, `docs/sdk/README.md` | изменить: `5.2.0`, таблица пакетов |
| `configurations/trade/domain/catalogs/contract_trade/model.go`, `model_test.go` | новый: `ContractTrade`, `Validate`, `Reader`, код, `BeforeWrite` |
| `configurations/trade/infrastructure/storage/postgres/contract_trade_repo/repo.go` | новый: `ContractPriceType` |
| `configurations/trade/infrastructure/storage/postgres/price_type_repo/repo.go`, `domain/catalogs/price_type/model.go` | изменить: `Referenced` с `cat_contracts__trade`; текст `CodeCurrencyLocked` |
| `configurations/trade/domain/documents/customer_order/state.go`, `model_test.go` | изменить: `ApplyContractPriceType` |
| `configurations/trade/content/register.go`, `configuration.go`, `configuration_test.go` | изменить: расширение, порядок хуков, `Version` `3.1.0`, `APIVersion` `5.2.0` |
| `db/configuration/trade/00001_trade_catalogs.sql` | изменить: `cat_contracts__trade` |
| `configurations/trade/content/contract_price_type_integration_test.go` | новый: интеграционные тесты |
| `frontend/configuration/trade/**/generated/*`, `frontend/tests/unit/route-extensions.spec.ts` | перегенерировать; кейс `/catalog/contracts` |
| `docs/trade/README.md`, `docs/automotive/architecture.md`, `docs/systems/configuration-layers.md` | изменить: см. «Документация» |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | Два расширения одного справочника платформы | `./cmd/scaffold` · `TestTwoExtensionsOfOnePlatformCatalog` (интеграционный) | Два `v1.Extend[counterparty.Counterparty, …]` с разными владельцами: `Build` без паники; создание пишет обе таблицы; фильтр по колонке каждого расширения находит элемент |
| 2 | Проверки вида цен договора | `./configurations/trade/domain/catalogs/contract_trade` · `TestBeforeWrite/*`, `TestValidate` | Заглушки. Пусто → `Get` не вызывается. `id.Nil()` → 400. `TypeSupply` → `TRADE_CONTRACT_PRICE_TYPE_FOR_SUPPLY`. `TypeOther` → без ошибки. Неизвестный → `TRADE_UNKNOWN_PRICE_TYPE`. Помечен и новый → `TRADE_INVALID_PRICE_TYPE`. Помечен и не изменён → без ошибки. Не помечен → `ContractPriceType` не вызывается. Другая валюта договора → `TRADE_PRICE_TYPE_CURRENCY_MISMATCH`. Договор без валюты → без ошибки |
| 3 | Подстановка из договора | `./configurations/trade/domain/documents/customer_order` · `TestApplyContractPriceType/*` | Создание, пустой вид цен, договор с видом цен → поле заполнено. Договор без вида цен → `nil`. Без договора → `ContractPriceType` не вызывается. Явный вид цен → не перезаписан. Изменение → не вызывается. Ошибка порта → возвращена |
| 4 | Договор через HTTP платформы | `./configurations/trade/content` · `TestContractPriceTypeIsServedWithTheContract` | `POST /catalog/contracts` с `priceTypeId` → 201, строка в `cat_contracts__trade`, `GET` отдаёт `priceTypeId` и `priceType {id, name, code}`. `PUT` без поля сохраняет, с `null` очищает, нулевой UUID → 400. Фильтр `price_type_id eq` находит договор, `isNull` находит договор без строки расширения. Договор поставщика с полем → 422. Смена валюты договора или типа на `supply` без поля в теле → 422, договор не изменён (версия прежняя). Помеченный и не изменённый вид цен сохраняется |
| 5 | Новый заказ получает вид цен договора, а не молча основной | `./configurations/trade/content` · `TestContractPriceTypeFillsANewOrder` | Основной «Розничная», у договора «Оптовая», установки цен обоих. `POST` заказа с договором без `priceTypeId` → «Оптовая» и оптовая цена; то же с `postImmediately`. Договор `other` → то же. Без договора → «Розничная». Явный `priceTypeId` → он. `PUT` с другим договором → вид цен прежний. Вид цен договора помечен → 422 `TRADE_INVALID_PRICE_TYPE`. Договор без валюты с видом цен в USD, заказ в RUB → 422 `TRADE_PRICE_TYPE_CURRENCY_MISMATCH`. `PostAndSave` сохранённого черновика версии 1 → вид цен не подставлен |
| 6 | Валюта вида цен из договора неизменна | `./configurations/trade/content` · `TestContractPriceTypeLocksCurrency` | Вид цен только в договоре → смена валюты 422 с новым текстом. Помеченный договор тоже блокирует. После очистки `priceTypeId` в `null` смена проходит. Параллельно: открытая транзакция записи договора держит `FOR SHARE`, смена валюты ждёт и после коммита договора получает 422 |
| 7 | Удаление помеченных | `./configurations/trade/content` · `TestContractPriceTypeBlocksDeletion` (реестр метаданных из `v1.NewRouter`) | Помеченный вид цен в договоре → `blocked`, источник «Договор», поле `priceTypeId`. `DeleteMarked([договор, вид цен])` одним вызовом удаляет оба и строку расширения |
| 8 | FLS договора | `./configurations/trade/content` · `TestContractPriceTypeFollowsFieldPolicy` | Скрыто чтение и запись: поле и представление `priceType` не отдаются, `POST` с полем → 403, маскированная форма (`priceTypeId: null` не передан) сохраняет значение, фильтр `price_type_id` → 403. Чтение разрешено, запись запрещена: `PUT` с изменённым полем → 403 |
| 9 | Импорт договоров | `./configurations/trade/content` · `TestContractPriceTypeImport` | Файл с колонкой «Вид цен продажи» загружается. Строка договора поставщика с видом цен → файл откатывается целиком. Повторная загрузка без колонки сохраняет значения |
| 10 | SDK и версии | `./internal/architecture/...`, `./pkg/sdk/...`, `./configurations/trade/content` · `TestConfiguration…`, `./configurations/automotive/content` · `TestAutomotiveKeepsTheConfigurationContract` | Фасад зелёный; `sdk.APIVersion == "5.2.0"`; `trade.APIVersion() == "5.2.0"`, `Version == "3.1.0"`; `automotive` на `trade` `3.1.0` собирается (`Assemble`) |
| 11 | Контракты и фронтенд | `go run ./cmd/http-contracts -check`, `make check-configurations`, `npx tsc --noEmit`, `npm run lint`, `npx vitest run tests/unit/route-extensions.spec.ts` | Зелёные. Кейс слияния `tradeRoutes` с `/catalog/contracts`: поле `priceTypeId` — пропуск, `null`, UUID |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/... ./pkg/sdk/... ./internal/infrastructure/storage/postgres/catalog_repo/... ./internal/infrastructure/storage/postgres/document_repo/...
go test -short ./configurations/trade/... ./configurations/automotive/...
golangci-lint run ./pkg/sdk/... ./internal/infrastructure/storage/postgres/... ./configurations/trade/... ./configurations/automotive/...
go run ./cmd/http-contracts -check
make check-configurations
cd frontend && npx tsc --noEmit && npm run lint && npx vitest run tests/unit/route-extensions.spec.ts
```

Интеграционные тесты (файл `integration` задачи, его запускают gates):
```bash
METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable \
  go test -tags integration -p=1 -count=1 -v -run '^(TestContractPriceType.*|TestPriceType.*|TestOrderLinesTakeThePriceList)$' ./configurations/trade/content/
METAPUS_TEST_ADMIN_DSN=… go test -tags integration -p=1 -count=1 -v -run '^(TestTwoExtensionsOfOnePlatformCatalog|TestPlatformCatalogExtensionIsServedWithTheCatalog)$' ./cmd/scaffold/
```

## Документация
- `docs/trade/README.md`: вид цен продажи в договоре (`cat_contracts__trade`), порядок «договор → основной» и отказ при неприменимом виде цен договора; «Что ещё не входит» — без «вида цен по договору».
- `docs/automotive/architecture.md`, раздел 7, этап 2: «вид цен по договору — сделано (срез 016)».
- `docs/systems/configuration-layers.md`, «Этап B»: расширение применимо и базой к справочникам платформы (`cat_contracts__trade`); у одного справочника может быть несколько расширений разных слоёв.
- `docs/sdk/CHANGELOG.md`, `docs/sdk/README.md`: `5.2.0`, пакет `catalogs/contract`.
