# Задача 018, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/018-line-price-point/spec.md`. Срез — механизм точек замены поведения базы (аналог `&Вместо`/`&Вокруг` 1С в границах, которые объявила база) и первая точка базы `trade`: расчёт цены строки заказа покупателя. Потребитель в плане — матрица наценок надстройки «Автобизнес».

Контекст. Стадия MVP: клиентов нет, совместимость не держим, легаси удаляется сразу. `main` после коммита c03b15f6.

Прочитай:
- план: `docs/automotive/architecture.md` (§1 таблица «как модель 1С ложится на слои», §4.4 матрица наценок, §5, §6, §7 этап 1);
- слои и надстройки: `docs/systems/configuration-layers.md` (контракт базы и надстройки, срезы 1–6, «Пока не сделано»), `docs/systems/extension-api.md` §3;
- реестр и слои: `internal/infrastructure/http/v1/factory_registry.go` (`RegisterInLayer`, `RegistrationLayer`), `internal/configuration/stack.go` (`stacked.registerLayers`, `CheckStack`, `Assemble`), как проверяются слои у движений надстройки (`AddMovements`, `Sources`) — `internal/infrastructure/http/v1/auto_extension.go` и соседние;
- SDK: `pkg/sdk/registry/registry.go`, `pkg/sdk/sdk.go`, `docs/sdk/CHANGELOG.md`, `docs/sdk/README.md`;
- цены базы: `configurations/trade/domain/documents/customer_order/state.go` (`BeforeSave`, `FillPrices`, `ApplyPriceType`), `configurations/trade/content/register.go`, `configurations/trade/content/configuration.go`, `configurations/trade/domain/registers/item_prices`, `configurations/trade/domain/documents/goods_issue/basis.go`, тест `TestOrderLinesTakeThePriceList` в `configurations/trade/content/stock_integration_test.go`;
- надстройку: `configurations/automotive/content/configuration.go`, `register.go`;
- присвоение `line_id` строкам: `internal/infrastructure/http/v1/auto_dto.go` (~470), `auto_part_extension.go` (~280);
- скилл `metapus-architecture` (`.agents/skills/metapus-architecture/SKILL.md`).

Оцени:
1. **Домен.** Правильна ли граница точки «расчёт цены строки»: что в запросе (дата, вид цен, валюта, покупатель, договор, строки с `LineID`, номенклатурой, количеством), что в ответе, только строки без цены. Хватит ли этого матрице наценок (от закупочной цены, ценовая группа, бренд, округление), скидкам по количеству и цене по договору — и чего не хватает так, что придётся ломать порт. Как это решено в 1С (УТ/КА: `ЦенообразованиеСервер`, расчёт цен по формулам), SAP (pricing procedure, condition technique), ERPNext (Pricing Rule).
2. **Механизм.** Обёртка `func(next I) I` против отдельных «вместо/до/после»; состояние в реестре, а не в переменной пакета; проверки слоя (объявляет только база, заменяет только надстройка, одна замена, после `Get` — нельзя); паника на сборке против ошибки; ленивый `Get` через `sync.Once`; место кода (`internal/infrastructure/http/v1`) и фасад SDK. Нужна ли платформе точка вообще или базе хватило бы своего порта и функции регистрации — и чем это хуже.
3. **Версии.** Мажорная `trade 5.0.0` из-за смены сигнатур `FillPrices`/`BeforeSave`, SDK `5.4.0`, `automotive.BaseVersion 5.0.0`.
4. **Сквозные механизмы.** Полнота таблицы: транзакции, права, проведение, запись с проведением, ввод на основании, что упущено.
5. **Критерии и тесты.** Докажут ли они утверждения; реалистична ли тестовая надстройка в `configurations/trade/content` (`configuration.AddOn` без миграций, база не импортирует надстройку). Чего не хватает.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, ….
