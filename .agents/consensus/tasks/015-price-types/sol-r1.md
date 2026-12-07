## Сделано

- Добавил справочник «Виды цен» и PostgreSQL-адаптер в `price_type` и `price_type_repo`. Основной вид цен назначается отдельно для каждой валюты. Пометка удаления снимает признак основного, а ссылки из документов и регистра блокируют смену валюты.
- Связал заказ и установку цен со справочником. Новый заказ получает основной вид цен своей валюты, а строки без цены — цену выбранного вида на дату заказа. Регистр `item_prices` хранит цены с точностью до секунды.
- Обновил миграции `trade` `00001`, `00002` и `00004`, регистрацию движений для политик полей, демо-сид, навигацию и сгенерированные HTTP-контракты. Поднял `trade.Version` и `automotive.BaseVersion` до `3.0.0`. Обновил [документацию trade](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/trade/README.md) и [план Автобизнеса](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/automotive/architecture.md).

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./configurations/trade/domain/catalogs/price_type` · `TestBeforeSave/*` | `LockMain` предшествует `Lock`. Смена валюты при наличии ссылок даёт 422, без ссылок проходит. `ClearMain` получает новую валюту и ID сохраняемого вида, вызывается только для основного. У помеченного признак снимается. Нулевой UUID валюты даёт 400. |
| 2 | `./configurations/trade/domain/documents/customer_order` · `TestApplyPriceType/{main_on_create,no_main,explicit_on_create,empty_on_update}` | При создании основной ищется по валюте заказа. Проверены найденный основной, его отсутствие и явно указанный вид. При изменении пустое поле сохраняется без вызова `Main`. |
| 3 | `./configurations/trade/domain/documents/customer_order` · `TestApplyPriceType/{unknown,currency_mismatch,marked_new,marked_changed,marked_unchanged}`, `TestValidateRejectsNilPriceType` | Неизвестный вид, другая валюта и новый выбор помеченного вида дают соответствующие коды 422. Сохранённая ссылка на тот же помеченный вид допускается. Нулевой UUID даёт 400. |
| 4 | `./configurations/trade/domain/documents/price_setting` · `TestBeforeSave/*`, `TestValidateRejectsNilReferences`, `TestRegisterMovementsRecordThePriceType` | Проверены неизвестный вид, несовпадение валют, новый выбор помеченного и сохранение прежней ссылки. Нулевой UUID вида или валюты даёт 400 при валидации и проверке проведения. Обе записи содержат вид и валюту шапки, номенклатуру и цену своей строки. |
| 5 | `./configurations/trade/content` · `TestOrderLinesTakeThePriceList` | Розница и опт заданы для одной номенклатуры. Из двух оптовых установок одного дня выбирается действующая на момент заказа. Проверены сумма, сохранение ручной цены, пустой вид, замена цены при перепроведении и её исчезновение после `Unpost`. |
| 6 | `./configurations/trade/content` · `TestPriceTypeMainFillsANewOrder` | `POST` с пропущенным полем и с `null` сохраняет основной вид, цену и сумму. `PUT` с `null` очищает ссылку. Нулевой UUID даёт 400. Для черновика версии 1 проверены хук `PostAndSave` и успешное проведение через `POST /:id/post` с пустым видом цен. |
| 7 | `./configurations/trade/content` · `TestPriceTypeMainPerCurrency` | Основные в RUB и USD сосуществуют. Назначение B снимает признак с A и увеличивает его версию. Пометка и снятие пометки оставляют B неосновным. Две конкурирующие транзакции завершаются успешно и оставляют ровно один основной в RUB. |
| 8 | `./configurations/trade/content` · `TestPriceTypeCurrencyIsLockedOnceUsed` | Валюта меняется до появления ссылок. После сохранения черновика смена даёт 422 `TRADE_PRICE_TYPE_CURRENCY_LOCKED`. При проведении черновика запись регистра получает валюту вида цен. |
| 9 | `./configurations/trade/content` · `TestPriceTypeReferencedIsNotDeleted` | Ссылки из черновика установки, заказа и регистра по отдельности дают `blocked`. Обработка сохраняет три связанных вида и удаляет вид без ссылок. |
| 10 | `./configurations/trade/content` · `TestPriceSettingMovementsFollowFieldPolicy/{description,price_type_id}` | Скрытие комментария сохраняет все четыре поля движения. Скрытие вида цен убирает его из колонок и данных, сохраняя номенклатуру, валюту и цену. |
| 11 | `./configurations/trade/content` · `TestPriceTypeImportTwoMains` | HTTP-импорт XLSX создаёт оба вида в RUB. Основным остаётся второй по порядку, у первого признак снят. |
| 12 | `./configurations/trade/content` · `TestOrderLinesTakeThePriceList` | Создание свежего тенанта проходит со сверкой `reg_item_prices` с декларацией регистра. |
| 13 | `./configurations/trade/content` · `TestSeedMakesAMainPriceType/*` | Два запуска дают один основной `PT-000001` в RUB. При существующем основном демо-вид создаётся неосновным. Без RUB или без `Demo` записи отсутствуют. |
| 14 | `./internal/architecture/...`, `./configurations/automotive/content` · `TestAutomotiveKeepsTheConfigurationContract` | Архитектурные проверки прошли. Сборка стека через `configuration.Assemble` принимает `automotive` на `trade` `3.0.0`. Контракты и фронтенд проверены командами ниже. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/...` — прошёл.
- `go test -short ./configurations/trade/... ./configurations/automotive/...` — прошёл.
- `golangci-lint run ./configurations/trade/... ./configurations/automotive/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — контракты совпадают.
- `make check-configurations` — собраны `none`, `crypto`, `trade` и `automotive`.
- `cd frontend && npx tsc --noEmit && npm run lint` — обе проверки прошли.
- Интеграционный прогон из спецификации на PostgreSQL — прошёл. Полный интеграционный прогон пакетов `trade/content` и `automotive/content` — тоже прошёл.
- `git diff --check` — прошёл.

## Отступления

- `ApplyPriceType` принимает дополнительный аргумент с сохранённым видом цен. Регистрация получает его через репозиторий документа, а доменный хук сравнивает его с выбранным значением, чтобы отличить сохранённую ссылку от нового выбора помеченного вида.
- В критерии 6 `postImmediately` относится к HTTP-созданию с новым ID. Для черновика версии 1 сервисный тест проверяет цепочку `BeforeCreate` в `PostAndSave` до попытки повторной вставки, а HTTP-тест проводит тот же черновик через штатный `POST /:id/post`.

## Вопросы к архитекторам

- Нет.