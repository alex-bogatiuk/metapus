# 015 — ревью Lead, цикл 1 (до чтения Neon)

Прочитал целиком: `price_type/model.go`, `price_type_repo/repo.go`, `customer_order/state.go` (`BeforeSave`, `ApplyPriceType`, `FillPrices`), `price_setting/model.go`, `content/register.go` (`configurePriceTypeHooks`, `priceSettingRegistration`), `seed.go`, миграции 00001, 00002, 00004, тесты `price_type_integration_test.go` (особенно гонку и черновик `PostAndSave`), `TestApplyPriceType`, документацию.

## Матрица критериев

| # | Тест | Доказывает? |
|---|---|---|
| 1 | `price_type` · `TestBeforeSave/*` | да: порядок `LockMain` → `Lock`, блокировка валюты, `ClearMain` только для основного, помеченный |
| 2–3 | `customer_order` · `TestApplyPriceType/*`, `TestValidateRejectsNilPriceType` | да, все 9 состояний и `id.Nil()` |
| 4 | `price_setting` · `TestBeforeSave/*`, `TestRegisterMovementsRecordThePriceType` | да |
| 5 | `TestOrderLinesTakeThePriceList` | да: две установки в день, `Unpost`, пустой вид цен |
| 6 | `TestPriceTypeMainFillsANewOrder` | да. Подтест черновика `PostAndSave` регистрирует наблюдающий хук после штатных: показывает, что штатный хук не подставил вид цен. Сложно, но доказывает |
| 7 | `TestPriceTypeMainPerCurrency` | да: две транзакции открыты до старта, обе успешны, основной ровно один. Пометка и снятие пометки — через HTTP |
| 8 | `TestPriceTypeCurrencyIsLockedOnceUsed` | да |
| 9 | `TestPriceTypeReferencedIsNotDeleted` | да |
| 10 | `TestPriceSettingMovementsFollowFieldPolicy` | да |
| 11 | `TestPriceTypeImportTwoMains` | да |
| 12–14 | gates | зелёные |

## Замечания

| # | Тяжесть | Место | Замечание |
|---|---|---|---|
| L1 | nit | `configurations/automotive/content/configuration.go:45` | Комментарий «built for «Торговля и сервис» 2.0» не обновлён до 3.0 |
| L2 | minor | `configurations/trade/domain/catalogs/price_type/model.go` | У экспортируемых `Definition`, кодов, `PriceType`, `Info`, `BeforeSave` нет doc-комментариев. Соседние пакеты базы (`order_state`, `price_setting`) их пишут: это публичный API базы для надстроек |
| L3 | minor | `configurations/trade/content/register.go:109-127` | `configurePriceTypeHooks` читает сохранённый документ целиком (`Repo.GetByID` с табличными частями) при каждой записи заказа и установки цен, только чтобы узнать прежний вид цен. Для заказа это второе чтение при создании (первое — в `configureSettlementHooks`). Корректно; оптимизация (чтение одной колонки) — вне среза |

`coverage-r1.txt`: непокрыты только ветки ошибок SQL и `return err`. Дефектов за ними не нашёл.

Блокеров и major нет.
