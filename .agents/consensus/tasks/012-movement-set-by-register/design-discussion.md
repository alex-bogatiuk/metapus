# 012 — обсуждение проектирования

## Раунд 1 (Neon, `agree_with_changes`)

| # | Важность | Решение Lead |
|---|---|---|
| N1 | major | принято: `TestAddOnSourcesAreCollectedOnce` переписан на сбор через `Engine.Post` (критерий 4), комментарий `TestVisitorStampsTheDocumentsMovements` правится, CHANGELOG 5.0.0 называет удаление `accumulation.collected`, повторный вызов источников при прямом повторном `CollectMovements` и `IsEmpty()` пустого сбора. Механизм однократности — не маркер, а проверка дубликата имени visitor в движке (см. N2) |
| N2 | major | принято: обоснование «все источники чистые» неверно (`MonthClosing.RegisterMovements` читает БД, `refuseClosedMonth` опирается на вызов до сторно). Однократность держит движок: `AddVisitor` и оба `Install…PlanningVisitor` паникуют на втором visitor с тем же `Name()` при сборке движка. Проверено: имена visitor уникальны (`accumulation` и шесть ключей крипто), крипто ставит их в разные движки (`cryptoregisters.InstallPosting`, `cryptohttp.registerUnidentifiedReceiptRoutes`), `accumulation.Visitor` в `e.visitors` не ставит ни одна установка. Комментарий `Visitor` и `posting-engine.md` описывают, что он ставится только установщиками, а прямой повторный сбор перезаписывает лишь ключи последнего прохода |
| N3 | major | принято: `Registers() []string` — отсортированная копия ключей, `nil` у пустого набора; критерии 1, 2, 5 проверяют точный состав |
| N4 | major | принято: `TestAddOnMovementSourcesAreRegisteredInEachStack` (`4.2.0` → `sdk.APIVersion`, `4.3.0` → `5.1.0`) и кейсы `v5.0.7`, `5.0`, `five` в `TestCompatible` |
| N5 | major | принято: `SetMovements` с `nil` или пустым срезом/массивом/картой (длина через `reflect`) удаляет ключ, опустевшая карта обнуляется; комментарий `RegisterVisitor` — «заменяет»; критерий 1 проверяет `nil`, `[]int{}`, `[]int(nil)` |
| N6 | major | принято: матрица пяти сочетаний `Source` × источник надстройки (критерий 5); `integration` дополнен `TestRecorderInformationRegisterFollowsItsDocuments`, `TestMonthClosingCostsSalesAtTheMonthsAverage`, `TestMerchantCreditBelowThreshold…`, `TestProviderOpeningConcurrentReplay…` — все шесть крипто-регистров. Тест лога через `Engine.Post` не нужен: лог понижен до `Debug` (N8), пустой набор проверяет критерий 2 |
| N7 | minor | принято: `internal/platform/extension.go` убран (в нём нет набора движений), добавлен `.agents/skills/metapus-architecture/references/patterns.md:137-138`, правка `posting-engine.md` уточнена |
| N8 | minor | принято: «document generated no movements» — `Debug`; проведение без движений штатно, а без маркера `Warn` писался бы на каждом таком документе, в том числе пакетно |
| N9 | minor | принято: `git grep` вместо `rg` (у Sol и gates его может не быть), шире шаблон `.Extensions`, `golangci-lint --build-tags integration` с `./cmd/scaffold/...` |
| N10 | nit | принято: `cryptoposting.CryptoBalanceMovements` не вызывается нигде (`grep`) — удаляется; формулировки «Автобизнес» и `MovementsOf[T]` исправлены |

## Решение
Все возражения приняты, несогласованных `blocker`/`major` нет — второй раунд не нужен. Существенное отличие от предложений Neon: однократность сбора обеспечивает проверка дубликата имени visitor при сборке движка (N1, N2), а не сохранение маркера и не документация. Это закрывает и случай `AddVisitor(accumulation.Visitor{})`, который Neon назвал главным риском, и любой другой дубликат. Спецификация — `agreed`.
