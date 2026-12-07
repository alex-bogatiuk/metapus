# Задача 015, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/015-price-types/spec.md`. Задача — виды цен в базовой конфигурации «Торговля и сервис» (`configurations/trade`): справочник «Виды цен» с валютой и признаком основного, измерение «вид цен» в регистре сведений «Цены номенклатуры», вид цен в документе «Установка цен» и в заказе покупателя с подстановкой основного. Это подготовка к точке замены «расчёт цены строки» и матрице наценок надстройки «Автобизнес».

Контекст. Стадия MVP: клиентов и production-данных нет, слоёв совместимости не делаем, миграции базы правятся в файлах-владельцах (`.agents/rules/GLOBAL.md` §0, `db/migrations/README.md`). Вид цен по договору сознательно вынесен в срез 016 (причина — в «Что не входит»).

Прочитай:
- `docs/automotive/architecture.md` (разделы 3, 6, 7), `docs/trade/README.md`, `configurations/automotive/configuration-requirements/Архитектура_отраслевой_надстройки_Автомагазин_и_Автосервис.md` (что ждёт надстройка от видов цен);
- `configurations/trade/domain/registers/item_prices/record.go`, `domain/documents/price_setting/model.go`, `domain/documents/customer_order/model.go`, `state.go`, `domain/catalogs/order_state/model.go` (образец порта `Statuses`), `domain/settlement_parties/parties.go` (образец кодов ошибок и основной организации), `content/register.go`, `content/seed.go`, `content/stock_integration_test.go` (`TestOrderLinesTakeThePriceList`);
- `db/configuration/trade/00001_trade_catalogs.sql`, `00002_trade_stock.sql`, `00004_trade_prices.sql`;
- `internal/infrastructure/storage/postgres/migration/information.go` (проверка DDL регистра сведений), `docs/systems/settings-system.md`, `docs/systems/marked-deletion.md`, `docs/systems/posting-engine.md`;
- `.agents/skills/metapus-architecture/SKILL.md` или скилл `metapus-architecture`.

Оцени:
1. Предметную модель против УНФ/УТ/ERPNext (Price List): валюта у вида цен и копия валюты в документе и регистре; основной вид цен признаком в справочнике; ошибка при втором основном вместо снятия флага; необязательный вид цен в заказе с подстановкой при каждой записи; отказ при несовпадении валют. Что сломается на внедрении?
2. Готовит ли модель точку замены «расчёт цены строки» и матрицу наценок надстройки — не придётся ли менять регистр или сигнатуру снова в следующем срезе.
3. Правильность разреза: вид цен по договору в 016, ценовые группы и расчётные виды цен позже, вид цен на уровне шапки установки цен.
4. Полноту раздела «Сквозные механизмы платформы» — особенно проведение сохранённого документа без хуков, FLS, импорт, удаление помеченных, гонка двух основных.
5. Критерии приёмки: докажут ли тесты утверждения во всех названных состояниях; чего не хватает.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, ….
