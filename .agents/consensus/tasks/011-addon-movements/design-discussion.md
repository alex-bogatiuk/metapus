# 011 — обсуждение проекта

Neon, раунд 1: `agree_with_changes`, 9 возражений (3 blocker, 5 major, 1 minor). Lead проверил ключевые факты по коду:
- N1: плоский `MovementSources` в `readaccess/movements.go`, у заказа покупателя торговли `item_id ← goods.item_id`;
- N3: `docs/automotive/architecture.md:135` — «Регистр сведений, подчинён регистратору»;
- статусы заказа `Moves()` = «В работе» или закрыт;
- `PostAndSave` пишет движения до `Repo.Create`.

Все возражения приняты, spec → agreed, раунд 2 не нужен.

| # | Важность | Решение Lead |
|---|---|---|
| N1 | blocker | принято: `.Sources(register, columns)` у `AddMovements`; FLS «Движений документа» по паре (регистр, колонка), регистр надстройки — по её карте, базы — по `MovementSources`; `registerDocumentMetadata` копирует источники; критерий 6 `TestAddOnMovementsFollowFieldPolicy` |
| N2 | blocker | принято: слой — функция пакета `v1` с `defer`-восстановлением, не метод `FactoryRegistry` и не в `pkg/sdk`; помечается в `Compose`, `stacked.Register`, `stacked.Server`, `OwnHTTPContractBundles`; `AddMovements` — только из слоя надстройки со своим именем; симметричные коллизии ключей и таблиц регистров накопления и сведений |
| N3 | blocker | принято: «Рекомендации автомобилям» — регистр сведений `Recorder`, измерения `vin`, `recommendation_line_id`; ресурсы `item_id` (без FK), `description`, `quantity`, `urgent`; записи у заказа «В работе» и «Выполнен» с VIN; все четыре статуса в тесте |
| N4 | major | принято: доменная функция получает данные надстройки параметрами, обёртка в `content/register.go`; геттеры только для чтения у `Extension`, `PartExtension`, `AddedPart` |
| N5 | major | принято: `Extension.beforeWrite` сохраняет хранимое значение при отсутствующем слоте, `ExtendedParts` реализует `DocumentPartsRestorer`; документация про прямой `engine.Post`; регистры надстройки без FK на регистратор |
| N6 | major | принято: проверка владельца на каждой записи `Collect` в общий `out`; незарегистрированный ключ и регистры сведений базы закрыты; один сбор в `BeginControl` с датой документа; установка от реестра — один visitor и один контролёр; `information.Install` не ставит второй пустой visitor; проверки целей — в установке |
| N7 | major | принято, tooling_gap: архитектурный тест `TestAddOnsDoNotWriteBaseRegisters` (изменяющие методы регистров базы), рантайм-проверка остаётся; долг `PostingModules` надстройки — в «Что не входит» |
| N8 | major | принято: исправлено утверждение про `SetDeletionMark(true)`; критерии 2–5, 8, 9 расширены подтестами (пути проведения, откат при ошибке источника, нехватка при отмене и перепроведении, два источника в один регистр, только сведения, один сбор, статусы, две строки одной номенклатуры, `Up → Down → Up`); `serveTradeDocuments` — поставщики движений и `MovementRefResolver` |
| N9 | minor | принято: отдельный список источников в `FactoryRegistry`; ограничение `DocumentModel[T]` |
