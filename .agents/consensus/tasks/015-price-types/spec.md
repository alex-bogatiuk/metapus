# 015 — Виды цен в «Торговле и сервисе»

> План: `docs/automotive/architecture.md#7-этапы`, этап 2 «База `trade` — MVP», пункт «виды цен»; подготовка к точке замены «расчёт цены строки» (этап B) · Статус: agreed (раунд 1, `design-discussion.md`)

## Зачем
Сейчас у базы `trade` одна цена продажи: регистр «Цены номенклатуры» хранит цену по номенклатуре, и заказ покупателя берёт её, если валюта совпадает с валютой заказа. Розница, опт и цены для сервиса так не разделяются. Срез вводит справочник «Виды цен» (как `ВидыЦен` в УНФ), ведёт хранимые цены в разрезе вида и выбирает цену заказа по его виду цен.

Срез фиксирует только ключ регистра хранимых цен: (вид цен, номенклатура, момент). Будущая точка замены «расчёт цены строки» будет принимать расширяемую структуру контекста документа и строки: организация, покупатель, договор, склад, вид цен (в том числе расчётный, без записей в регистре), валюта, дата, количество. Это как `KOMK/KOMP` в SAP SD или `ПараметрыРасчетаЦен` в УНФ (N12). Регистр под неё менять не придётся.

## Что входит
1. **Справочник «Виды цен»** `price_type`, таблица `cat_price_types`, маршрут `price-types`, серия кодов `PT`. Реквизиты:
   - `CurrencyID id.ID` — валюта цены, обязательна (`ВалютаЦены` в УНФ). `Validate` отклоняет `id.Nil()` (400);
   - `IsMain bool` — «Основной вид цен в своей валюте»: его получает новый заказ в этой валюте, если вид цен не указан.
2. **Основной вид цен — не больше одного активного на валюту** (N6). Хук `BeforeCreate`/`BeforeUpdate` справочника (`price_type.BeforeSave(reader)`):
   1. Помеченный элемент с `IsMain` сохраняется, но признак у него снимается: `IsMain = false`.
   2. Если `IsMain`, **первой** берёт рекомендательную блокировку валюты: `pg_advisory_xact_lock(hashtext('trade_main_price_type:' || currency_id))`, где валюта — новая. Порядок важен: блокировка валюты берётся раньше блокировки строки. Иначе две транзакции, которые делают основными разные элементы одной валюты, сцепятся: каждая держит свою строку и ждёт чужую.
   3. Берёт блокировку своей строки: `Lock(ctx, id)`, то есть `SELECT currency_id FROM cat_price_types WHERE id = $1 FOR UPDATE`; у нового элемента строки нет.
   4. Если валюта у сохранённого элемента меняется и на вид цен есть ссылки (`doc_price_settings`, `doc_customer_orders`, `reg_item_prices`), возвращает 422 `TRADE_PRICE_TYPE_CURRENCY_LOCKED` «Валюту вида цен нельзя изменить: по нему уже есть цены или заказы. Заведите новый вид цен» (N3).
   5. Если `IsMain`, снимает признак с других активных основных в той же валюте: `UPDATE … SET is_main = FALSE, version = version + 1 WHERE is_main AND currency_id = $1 AND id <> $2 AND NOT deletion_mark AND _deleted_at IS NULL`. Так ведёт себя `currency.Service.clearBase` в платформе. Импорт XLSX не зависит от порядка строк, а окна без основного нет (N6).
3. **Пометка удаления снимает признак основного** — триггером базы `trade` (N2): `BEFORE UPDATE OF deletion_mark ON cat_price_types … WHEN (NEW.deletion_mark AND NOT OLD.deletion_mark) SET NEW.is_main = FALSE`. Фазу `TransactionSetDeletionMark` `pkg/sdk` не выставляет, а `SetDeletionMark` не вызывает `Before*`-хуков. Поэтому снятие пометки возвращает обычный вид цен и не нарушает уникальный индекс. Частичный уникальный индекс `idx_cat_price_types_main ON cat_price_types (currency_id) WHERE is_main AND NOT deletion_mark AND _deleted_at IS NULL` остаётся страховкой. До него конфликт не доходит: записи сериализуются рекомендательной блокировкой (п. 2.2), а снятие пометки возвращает элемент неосновным.
4. **Регистр «Цены номенклатуры» в разрезе вида цен.** `item_prices.Record`: измерения `PriceTypeID` (первое), `ItemID`; ресурсы `Price`, `CurrencyID`. Валюта остаётся ресурсом: по ней `information.Schema` форматирует суммы движений. Она всегда равна валюте вида цен, потому что валюта используемого вида цен не меняется (п. 2.4). **Периодичность — `information.Second`** вместо `Day` (N10): несколько установок цен в день по одному виду цен и номенклатуре не конфликтуют, а сутки не сдвигаются по часовым поясам. Ключ `reg_item_prices` — `(period, price_type_id, item_id)`.
5. **Документ «Установка цен».** В шапке `PriceTypeID id.ID` — обязательный (`binding:"required"`). `CurrencyID` остаётся обязательным полем, которое вводит пользователь, как сейчас (N1, вариант А). Форма поэтому знает масштаб денег до сохранения. Хуки `BeforeCreate` и `BeforeUpdate` (`price_setting.BeforeSave(reader)`):
   - читают вид цен `Get(ctx, id)` с `FOR SHARE`;
   - если вида цен нет — 422 `TRADE_UNKNOWN_PRICE_TYPE`;
   - если вид цен помечен на удаление, а документ новый или вид цен в нём меняется (сохранённое значение отличается) — 422 `TRADE_INVALID_PRICE_TYPE` «Выберите действующий вид цен» (N5);
   - если валюта документа не равна валюте вида цен — 422 `TRADE_PRICE_TYPE_CURRENCY_MISMATCH` «Валюта документа не совпадает с валютой вида цен».

   `Validate` отклоняет `id.Nil()` у `PriceTypeID` и `CurrencyID` (400). Это действует и при прямом `engine.Post`. `RegisterMovements` — чистая функция шапки и строк. Проведение сохранённого черновика хуков не вызывает, но остаётся согласованным: валюта черновика проверена при записи, а валюта используемого вида цен не меняется (п. 2.4). `FOR SHARE` против `FOR UPDATE` в п. 2.3 закрывает гонку записи черновика со сменой валюты ещё не использованного вида цен (N3).
6. **Движения установки цен под FLS** (N7). Регистрация `priceSettingRegistration` с `MovementSources()`: `price_type_id ← price_type_id`, `item_id ← prices.item_id`, `price ← prices.price`, `currency_id ← currency_id`.
7. **Заказ покупателя.** В шапке `PriceTypeID *id.ID` «Вид цен», необязательный. `Validate` отклоняет `*PriceTypeID == id.Nil()` (400), как `ValidateOptionalReferences`. В `customer_order.BeforeSave(statuses, priceTypes)` перед `FillPrices` добавляется шаг `ApplyPriceType(ctx, priceTypes, order, creating bool)`:
   - **только при создании** (N4) — по правилу `configureSettlementHooks`: `BeforeCreate`, `GetVersion() <= 1` и `Repo.GetByID` отвечает `NotFound`, то есть `PostAndSave` сохранённого черновика созданием не считается. Если вид цен пуст, подставляется основной в валюте заказа `Main(ctx, currencyID)`. Если основного нет, поле остаётся пустым. При изменении пустой вид цен — осознанный выбор, и он сохраняется;
   - если вид цен указан: `Get` с `FOR SHARE`. Не найден — 422 `TRADE_UNKNOWN_PRICE_TYPE`. Помечен, а заказ новый или вид цен меняется — 422 `TRADE_INVALID_PRICE_TYPE`. Валюта вида цен не равна валюте заказа — 422 `TRADE_PRICE_TYPE_CURRENCY_MISMATCH` «Валюта вида цен не совпадает с валютой заказа»;
   - `FillPrices` берёт срез последних `item_prices` на дату заказа с фильтром `{"price_type_id": *order.PriceTypeID, "item_id": items}`. Без вида цен цены не заполняются. Строка со своей ценой её сохраняет.

   `BeforeSave` знает, создаётся ли заказ: регистрация передаёт отдельные функции для `OnBeforeCreate` и `OnBeforeUpdate`, а «создание» решается по образцу `configureSettlementHooks`.
8. **Порт чтения видов цен** в домене, пакет `price_type`: интерфейс `Reader`:
   - `Get(ctx, id) (Info, error)` — `FOR SHARE`, без фильтра пометки удаления; `Info{ID, Name, CurrencyID, DeletionMark}`; не найден — ошибка с кодом `TRADE_UNKNOWN_PRICE_TYPE`;
   - `Main(ctx, currencyID) (Info, bool, error)` — активный основной в валюте;
   - `Lock(ctx, id) (currencyID id.ID, found bool, err error)` — `FOR UPDATE`;
   - `Referenced(ctx, id) (bool, error)`;
   - `LockMain(ctx, currencyID) error` — рекомендательная блокировка валюты;
   - `ClearMain(ctx, currencyID, except id.ID) error`.

   Реализация — `infrastructure/storage/postgres/price_type_repo`, querier из менеджера транзакций в контексте, без фильтра `_deleted_at` в `Get` (N5). Хуки получают `Reader` параметром и проверяются модульными тестами на заглушке.
9. **Коды ошибок** — в пакете `price_type`: `TRADE_UNKNOWN_PRICE_TYPE`, `TRADE_INVALID_PRICE_TYPE`, `TRADE_PRICE_TYPE_CURRENCY_MISMATCH`, `TRADE_PRICE_TYPE_CURRENCY_LOCKED`. Ошибки — `apperror.NewBusinessRule` (422); сообщения без ID и сумм.
10. **Миграции базы `trade`** — в файлах-владельцах (до релиза):
   - `00001_trade_catalogs.sql`: `cat_price_types` с колонками справочника по образцу `cat_customer_order_states`, `currency_id UUID NOT NULL REFERENCES cat_currencies(id)`, `is_main BOOLEAN NOT NULL DEFAULT FALSE`, индекс `(currency_id)`, частичный уникальный индекс из п. 3, триггер из п. 3 (функция `trade_price_type_clear_main_on_mark()`), `DROP` в `-- +goose Down` (N13);
   - `00002_trade_stock.sql`: `doc_customer_orders.price_type_id UUID REFERENCES cat_price_types(id)` и `idx_doc_customer_orders_price_type … WHERE price_type_id IS NOT NULL`;
   - `00004_trade_prices.sql`: `doc_price_settings.price_type_id UUID NOT NULL REFERENCES cat_price_types(id)` и индекс по нему; `reg_item_prices.price_type_id UUID NOT NULL REFERENCES cat_price_types(id)`, `PRIMARY KEY (period, price_type_id, item_id)`, индекс `(price_type_id, item_id, period DESC)` вместо `(item_id, period)` (N13). DDL регистра должен совпадать с `migration.InformationDDL` по объявлению в Go: это проверяет миграция тенанта.
11. **Регистрация и фронтенд.** `registry.Catalog[price_type.PriceType]` с хуками (`Configure`) и представлением «Вид цен» / «Виды цен». Навигация `frontend/configuration/trade/lib/navigation.ts`: иконка, маршрут `price-types`, подписи, пункт в справочниках. Сгенерированные контракты — `go run ./cmd/http-contracts`. Формы и списки строятся по метаданным.
12. **Демо-сид `trade`.** При `Demo`, если в `env.Currencies` есть `"RUB"`, создаёт вид цен `PT-000001` «Розничная» в рублях. Признак `is_main` ставится, только если активного основного в рублях нет (`NOT EXISTS`). Повторный запуск — `ON CONFLICT DO NOTHING` без цели, поэтому конфликт по любому уникальному индексу не роняет сид (N13). Рублей нет — запись в журнал, вид цен не создаётся. Без `Demo` сид видов цен не создаёт.
13. **Версия базы — `3.0.0`** (N8): меняются сигнатура `customer_order.BeforeSave`, ключ `item_prices` и обязательные поля `price_setting`. `automotive.BaseVersion()` — `3.0.0`, тест `configuration_test.go` — тоже.

## Что не входит
- **Вид цен по договору и контрагенту** — срез 016. Договор — справочник платформы (`internal/domain/catalogs/contract`), его модели нет в `pkg/sdk`. Нужны алиас модели в SDK, таблица `cat_contracts__trade` в истории базы и контракты HTTP расширения платформенного маршрута из слоя базы. Цепочка «договор → основной вид цен» встанет в тот же шаг создания заказа (п. 7).
- Точка замены «расчёт цены строки», ценовые группы, расчётные виды цен (базовый + наценка, округление), «цена включает НДС» — вместе с матрицей наценок. Заполнение цены в расходной накладной и перенос вида цен в `FromCustomerOrder` — вместе с точкой замены (N12).
- Разные виды цен в строках одной установки цен.
- Пересчёт цен между валютами и основной вид цен по курсу: основной задаётся в каждой валюте отдельно (п. 2).
- Перезаполнение цен при смене вида цен в заказе: заполняются только строки без цены.
- Перепроверка вида цен при проведении (`ValidateInTransaction`): не нужна, потому что валюта используемого вида цен неизменна (п. 2.4), а документ проверен при записи.

## Решения
- **Где живёт.** Виды цен — типовая логика торговли, поэтому они в базе `trade` (skill §2.1). Новый справочник — декларативная сущность (паттерн 1). Проверки с чтением БД — хуки, не `Validate`. Чтение — порт в домене и адаптер в инфраструктуре (паттерн 3).
- **Валюта у вида цен и неизменна после первого использования** (N3). Так устроено в УТ 11, УНФ и ERPNext: для новой валюты заводят новый прайс. Тогда записи регистра, черновики и закрытие старых заказов остаются согласованными без перепроверки при проведении, а срез последних не маскирует цены другой валюты.
- **Валюту документа вводит пользователь, сервер её сверяет** (N1). Если сделать поле только для чтения, форма до сохранения считает масштаб `MinorUnits` по базовой валюте и искажает цены в валютах с другим числом знаков (JPY, USDT). Декларативное наследование валюты от ссылки в AutoForm — платформенный механизм, он не входит в срез.
- **Основной — на валюту, новый снимает старый** (N6). Это прецедент платформы (`currency.clearBase`); импорт не зависит от порядка строк. Ошибка «основной уже задан» отвергнута: при переключении она оставляет окно без основного.
- **Признак снимает триггер при пометке удаления** (N2). Альтернативы — фаза `TransactionSetDeletionMark` в `pkg/sdk` или разбор именованных уникальных индексов в `BaseCatalogRepo`. Обе меняют платформу ради одного потребителя. Триггер локален для таблицы базы, и платформа о нём не знает.
- **Подстановка основного — только при создании** (N4), как основная организация в 004. Иначе пользователь не может очистить поле, а строки с нулевой ценой (гарантия, подарок) молча получат розничную цену.

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции трёх историй (`db/migrations/README.md`), существующие данные и объекты без новых строк | Только история базы `trade`, правка в файлах-владельцах (до релиза); платформа и надстройка не меняются. Данных клиентов нет (MVP). `doc_customer_orders.price_type_id` допускает `NULL`, остальные новые колонки — `NOT NULL`. FK проиндексированы, `Down` удаляет новые объекты. Триггер `cat_price_types` — в истории базы |
| HTTP API: тела запросов и ответов, пропуск поля / `null` / пустое значение, сгенерированные контракты фронта (`http-contracts`) | Новые маршруты `/price-types`. Заказ: `priceTypeId` можно пропустить или передать `null` — при создании подставится основной, при изменении останется пустым; нулевой UUID — 400. Установка цен: `priceTypeId` и `currencyId` обязательны, расхождение валют — 422. Контракты перегенерируются, `-check` зелёный |
| Формы и списки фронта: отображение, очистка значения, черновики форм | Формы по метаданным: «Вид цен» в заказе и установке цен, «Валюта» в установке цен остаётся редактируемой, поэтому масштаб денег известен до сохранения (N1). Очистка вида цен в существующем заказе сохраняется. Справочник — в навигации. Фронтенд-проверки: `npx tsc --noEmit`, `npm run lint` |
| Права: роли, FLS (политики полей), RLS (`auth-security.md`) | Права сущности `price_type` — автоматически. FLS: подстановка только при создании, поэтому запрещённое для записи `price_type_id` существующего заказа не меняется хуком (N4). Движения установки цен проецируются по `MovementSources` (N7). RLS не меняется |
| Фильтры, поиск в списке, `isNull`/`isNotNull` (`filtering.md`) | Фильтр по `priceTypeId` и `isNull` в заказах — по метаданным; поиск видов цен — по коду и наименованию |
| Поиск ссылок и связанные документы (`related-documents.md`) | Ссылки на вид цен находятся по метаданным и FK. В дерево подчинённости не входит |
| Удаление помеченных: план удаления, блокировки, циклы ссылок (`marked-deletion.md`) | Вид цен со ссылками из заказа, установки цен (в том числе черновика) или регистра — `blocked`; без ссылок удаляется. Пометка снимает признак основного (п. 3) |
| Загрузка и выгрузка XLSX (`data-import.md`) | Импорт справочника идёт через сервис, поэтому хуки работают: основной снимает прежний в своей валюте, порядок строк не важен. Смена валюты используемого вида цен импортом — 422 |
| Проведение, перепроведение, отмена проведения, регистры (`posting-engine.md`) | Установка цен пишет записи с видом цен, периодичность `Second`. Перепроведение заменяет записи, отмена удаляет. Проведение сохранённого черновика хуков не вызывает и согласовано за счёт неизменной валюты (п. 5) |
| Хуки, outbox, автоматизации, уведомления (`automation-engine.md`, `realtime-notifications.md`) | Хуки `Before*` с чтением и блокировками в транзакции записи. Снятие признака с другого вида цен — `UPDATE` с `version + 1` в той же транзакции; событий и outbox нет |
| Отчёты и дерево полей (`reporting-system.md`) | Регистров-источников отчётов срез не добавляет; `priceTypeId` — в дереве полей заказа |
| Печатные формы (`printing-system.md`) | Не затрагивает: печатных форм у заказа и установки цен в базе нет |
| Транзакции и конкурентная запись: версия объекта, блокировки (`transactions.md`) | Вид цен: `FOR UPDATE` своей строки при записи. Документы: `FOR SHARE` вида цен. Смена основного сериализуется рекомендательной блокировкой по валюте; ключ один, поэтому взаимоблокировки нет. Оптимистическая версия — как у всех |
| Многоарендность (`multi-tenancy.md`) | Не затрагивает: таблицы в базе тенанта, querier из контекста |
| `pkg/sdk`: публичный API и его версия | Не затрагивает: `registry.Catalog`, `Configure`, `information.Second`, `apperror`, `MovementSourceProvider` уже есть |

## Файлы
| Файл | Что |
|---|---|
| `configurations/trade/domain/catalogs/price_type/model.go` | новый: `Definition`, `PriceType`, `Validate`, `Info`, `Reader`, коды, `BeforeSave` |
| `configurations/trade/domain/catalogs/price_type/model_test.go` | новый: модульные тесты хука |
| `configurations/trade/infrastructure/storage/postgres/price_type_repo/repo.go` | новый: реализация `Reader` |
| `configurations/trade/domain/registers/item_prices/record.go` | изменить: `PriceTypeID`, `Second` |
| `configurations/trade/domain/documents/price_setting/model.go`, `model_test.go` | изменить/новый: `PriceTypeID`, `Validate`, `BeforeSave`, движения |
| `configurations/trade/domain/documents/customer_order/model.go`, `state.go`, `model_test.go` | изменить: `PriceTypeID`, `ApplyPriceType`, `FillPrices`, `BeforeSave` |
| `configurations/trade/content/register.go` | изменить: справочник, хуки, `priceSettingRegistration` |
| `configurations/trade/content/configuration.go`, `configurations/automotive/content/configuration.go`, `configuration_test.go` | изменить: версии `3.0.0` |
| `configurations/trade/content/seed.go` | изменить: демо-вид цен |
| `configurations/trade/content/stock_integration_test.go`, новый `price_type_integration_test.go`, `seed_integration_test.go` | интеграционные тесты |
| `db/configuration/trade/00001_trade_catalogs.sql`, `00002_trade_stock.sql`, `00004_trade_prices.sql` | изменить: п. 10 |
| `frontend/configuration/trade/lib/navigation.ts`, `frontend/configuration/trade/**/generated/*` | изменить, перегенерировать |
| `docs/trade/README.md`, `docs/automotive/architecture.md` | изменить: см. «Документация» |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | Хук вида цен: смена валюты используемого — 422; основной снимает основной своей валюты; помеченный не становится основным | `./configurations/trade/domain/catalogs/price_type` · `TestBeforeSave/*` | Заглушка `Reader`. Подтесты: `LockMain` вызывается до `Lock`; валюта меняется и `Referenced = true` → `TRADE_PRICE_TYPE_CURRENCY_LOCKED`; валюта меняется, ссылок нет → без ошибки; `IsMain` → `ClearMain(currency, self)` вызван; `IsMain = false` → не вызван; помеченный с `IsMain` → `IsMain` стал `false`, `ClearMain` не вызван; `Validate` с `id.Nil()` валютой → 400 |
| 2 | Заказ: подстановка основного только при создании и только в валюте заказа | `./configurations/trade/domain/documents/customer_order` · `TestApplyPriceType/*` | Подтесты: создание, основной в валюте заказа → его ID; создание, основного нет → `nil`; создание с указанным видом цен → не перезаписан; изменение с пустым видом цен → остаётся `nil`, `Main` не вызывается |
| 3 | Заказ: ошибки вида цен | `customer_order` · `TestApplyPriceType/unknown`, `/currency_mismatch`, `/marked_new`, `/marked_unchanged`; `TestValidateRejectsNilPriceType` | `TRADE_UNKNOWN_PRICE_TYPE`; `TRADE_PRICE_TYPE_CURRENCY_MISMATCH`; помеченный при создании → `TRADE_INVALID_PRICE_TYPE`; помеченный и не изменённый при изменении → без ошибки; `id.Nil()` → 400 |
| 4 | Установка цен: проверки и движения | `./configurations/trade/domain/documents/price_setting` · `TestBeforeSave/*`, `TestValidateRejectsNilReferences`, `TestRegisterMovementsRecordThePriceType` | Неизвестный, помеченный (новый документ), другая валюта → соответствующие коды; помеченный и не изменённый → без ошибки; `id.Nil()` у вида цен или валюты → 400; каждая запись `item_prices` содержит `PriceTypeID` и `CurrencyID` шапки, `ItemID` и `Price` строки |
| 5 | Цена заказа берётся по его виду цен на дату | `./configurations/trade/content` · `TestOrderLinesTakeThePriceList` (переписать) | Проведены установки «Розничная» и «Оптовая» на одну номенклатуру, две установки «Оптовой» в один день в разное время. Заказ с «Оптовой» получает последнюю на момент заказа оптовую цену и сумму, а более позднюю не берёт. Строка с ценой не меняется. `FillPrices` с `PriceTypeID = nil` ничего не заполняет. Перепроведение установки меняет цену. `engine.Unpost` установки убирает её цену из среза |
| 6 | Через сервис и HTTP: подстановка основного при создании, очистка при изменении, повторное проведение черновика | `./configurations/trade/content` · `TestPriceTypeMainFillsANewOrder` (HTTP, по образцу `settlement_http_integration_test.go`) | `POST` без `priceTypeId` → в сохранённом заказе основной и его цена; `POST` с `null` → то же; `PUT` с `null` → пусто; `postImmediately` сохранённого черновика с пустым видом цен (`version = 1`) → вид цен не подставлен; нулевой UUID → 400 |
| 7 | Основной вид цен: один на валюту, переключение, пометка | `./configurations/trade/content` · `TestPriceTypeMainPerCurrency` | Основной A (RUB) и основной C (USD) сосуществуют. Запись B (RUB) основным → у A признак снят, версия A выросла. Пометка B → признак снят. Снятие пометки с B → B не основной, ошибки нет. Две параллельные записи основных в RUB (две горутины, две транзакции) → обе успешны, основной ровно один |
| 8 | Валюта используемого вида цен неизменна | `./configurations/trade/content` · `TestPriceTypeCurrencyIsLockedOnceUsed` | Вид цен без ссылок меняет валюту. После черновика установки цен смена валюты → 422 `TRADE_PRICE_TYPE_CURRENCY_LOCKED`. Проведение черновика после попытки пишет запись в его валюте, равной валюте вида цен |
| 9 | Удаление помеченных | `./configurations/trade/content` · `TestPriceTypeReferencedIsNotDeleted` | Помеченный вид цен со ссылкой из черновика установки цен — `blocked`, со ссылкой из заказа — `blocked`, без ссылок — удаляется |
| 10 | Движения установки цен под FLS | `./configurations/trade/content` · `TestPriceSettingMovementsFollowFieldPolicy` (по образцу `TestSettlementMovementsFollowFieldPolicy`) | С политикой `["*", "-description"]` движения видны со всеми полями. С политикой, скрывающей `price_type_id`, поле вида цен в движениях скрыто, остальные видны |
| 11 | Импорт двух основных в одной валюте | `./configurations/trade/content` · `TestPriceTypeImportTwoMains` | Импорт файла, где два вида цен в RUB отмечены основными, проходит; основным остаётся последний по порядку |
| 12 | Схема `reg_item_prices` совпадает с объявлением | миграция тенанта в интеграционных тестах | Тенант создаётся без ошибки проверки DDL регистра сведений |
| 13 | Демо-сид | `./configurations/trade/content` · `TestSeedMakesAMainPriceType` | `Demo` с RUB: двойной запуск → один `PT-000001`, основной, в рублях. Активный основной в RUB уже есть → `PT-000001` создан неосновным. Нет RUB → видов цен нет, ошибки нет. `Demo = false` → видов цен нет |
| 14 | Архитектура, контракты, версии, фронтенд | `./internal/architecture/...`, `./configurations/automotive/content` · `TestConfiguration…` (`BaseVersion` = `3.0.0`), `go run ./cmd/http-contracts -check`, `make check-configurations`, `npx tsc --noEmit`, `npm run lint` | Всё зелёное без новых исключений; `CheckStack` принимает `automotive` на `trade` `3.0.0` |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/...
go test -short ./configurations/trade/... ./configurations/automotive/...
golangci-lint run ./configurations/trade/... ./configurations/automotive/...
go run ./cmd/http-contracts -check
make check-configurations
cd frontend && npx tsc --noEmit && npm run lint
```

Интеграционные тесты (файл `integration` задачи, его запускают gates):
```bash
METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable \
  go test -tags integration -p=1 -count=1 -v -run '^(TestOrderLinesTakeThePriceList|TestPriceType.*|TestPriceSetting.*|TestSeedMakes.*)$' ./configurations/trade/content/
```

## Документация
- `docs/trade/README.md`: справочник «Виды цен» (основной на валюту, валюта неизменна после использования, пометка снимает признак); регистр «Цены номенклатуры» — с видом цен, периодичность до секунды; заказ — вид цен и подстановка основного при создании; из «Что ещё не входит» убрать «виды цен», добавить «вид цен по договору (срез 016), расчётные виды цен, пересчёт по курсу».
- `docs/automotive/architecture.md`, раздел 7, этап 2: «виды цен — сделано (срез 015); вид цен по договору — следующий срез».
