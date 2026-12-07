# Задача 016, ревью, цикл 2

Проверь доработку среза 016 «Вид цен по договору» после цикла 1.

Материалы:
- **итог цикла 1**: `.agents/consensus/tasks/016-contract-price-type/review-r1.md` — твои N1–N5, решения Lead и что ушло исполнителю;
- **дельта с прошлого цикла** (основной материал): `.agents/consensus/tasks/016-contract-price-type/diff-r2-delta.patch`. Подтест гонки в `contract_price_type_integration_test.go` переписал исполнитель. Остальные файлы дельты (CHANGELOG, README, doc-комментарии, текст ошибки в `contract_trade/model.go`, комментарий в `pkg/sdk/sdktest/router.go`) правил Lead по N1, N4, N5 и L3;
- отчёт исполнителя: `.agents/consensus/tasks/016-contract-price-type/sol-r2.md`. Там выбор точки остановки и опыт без `FOR SHARE` через `go test -overlay`;
- полный diff для контекста: `.agents/consensus/tasks/016-contract-price-type/diff-r2.patch`;
- спецификация: `.agents/consensus/tasks/016-contract-price-type/spec.md`;
- строки без покрытия: `.agents/consensus/tasks/016-contract-price-type/coverage-r2.txt`. Gates зелёные: `gates-r2.log`, `integration-r2.log`.

Проверь:
1. **N2 закрыт?** Подтест `TestContractPriceTypeLocksCurrency/currency_update_waits_for_contract_commit`. Запись договора останавливается тестовым триггером `BEFORE INSERT ON cat_contracts` (advisory lock). Проверь: точка находится после `BeforeWrite` расширения и до вставки `cat_contracts__trade`; `PUT ... FOR UPDATE` в этот момент может ждать только `FOR SHARE` из `price_type_repo.Reader.Get`; тест упадёт без `FOR SHARE`. Проверь довод исполнителя, что хук из `Configure` сработал бы раньше `BeforeWrite` (`internal/infrastructure/http/v1/auto_registration.go`, `auto_extension.go`). Проверь, что тест не может повиснуть и не мешает другим тестам.
2. Правки Lead по N1, N4, N5 и L3: точны ли и полны ли.
3. Нет ли в дельте нового дефекта.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, … заново в этом цикле. У каждого замечания укажи файл, строку, тяжесть и причину (`spec_gap`, `executor_error`, `design_change`, `pre_existing`, `tooling_gap`). Замечания цикла 1, которые Lead записал без доработки (N3; вынос хелпера из N4), не повторяй, если нет нового довода.
