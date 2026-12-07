# Задача 018, ревью, цикл 1

Проверь реализацию среза 018 «Точки замены и расчёт цены строки заказа покупателя» по согласованной спецификации.

Материалы:
- спецификация: `.agents/consensus/tasks/018-line-price-point/spec.md`; решения раунда 1 — `design-discussion.md`; твои замечания проектирования — `neon-design-1.json`;
- полный diff от HEAD, включая новые файлы: `.agents/consensus/tasks/018-line-price-point/diff-r1.patch`;
- отчёт исполнителя с матрицей критериев и отступлениями: `.agents/consensus/tasks/018-line-price-point/sol-r1.md`;
- строки без покрытия: `.agents/consensus/tasks/018-line-price-point/coverage-r1.txt`;
- gates зелёные: `gates-r1.log`, `integration-r1.log`.

Читай изменённые функции целиком в рабочем дереве. Проверь:
1. Каждый критерий приёмки: тест доказывает утверждение во всех названных состояниях. Открой каждый тест: `internal/infrastructure/http/v1/points_test.go`, `internal/configuration/stack_test.go` (`TestStackResolvesReplacementPoints`), `configurations/trade/domain/documents/customer_order/state_test.go`, `configurations/trade/domain/pricing/pricing_test.go`, `configurations/trade/content/line_price_point_integration_test.go`, изменения `stock_integration_test.go` и тестов версий.
2. Механизм (`internal/infrastructure/http/v1/points.go`, поля `FactoryRegistry`, `NewRouter`, `configuration.Compose`, `OwnHTTPContractBundles`, `pkg/sdk/registry`): проверки слоя, идентичности дескриптора, порядка, `nil`; состояние в реестре, а не в пакете; идемпотентность `ResolvePoints`; нет ли пути сборки (сервер, воркер, сид, тенант, `sdktest`), где точка остаётся неразрешённой и `Get` паникует в рантайме.
3. Порт `pricing.LinePricer` и `RegisterPrices`: контракт (серверный расчёт, ошибки без цен, только чтение), совпадение с прежним поведением; `LineAmount` (округление, переполнение).
4. `customer_order.FillPrices` и `BeforeSave`: выдача `LineID`, проверка ответа до применения, ручные цены, повторная запись и перепроведение.
5. Документация (`configuration-layers.md`, `extension-api.md`, `docs/automotive/architecture.md`, README `trade`, SDK README и CHANGELOG) и версии (SDK 5.4.0, `trade` 5.0.0, `automotive.BaseVersion` 5.0.0).

Замечания Lead (без тебя) — `review-r1-lead.md`; не читай его до своего вывода.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, …; у каждого — файл, строка, тяжесть и причина (`spec_gap`, `executor_error`, `design_change`, `pre_existing`, `tooling_gap`).
