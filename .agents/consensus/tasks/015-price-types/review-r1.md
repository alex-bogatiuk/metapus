# 015 — ревью, цикл 1 (сводное)

Neon: `approve`, 0 blocker, 0 major, 4 minor, 2 nit. Lead: 0 blocker, 0 major, 2 minor, 1 nit.

| # | Автор | Тяжесть | Суть | Решение |
|---|---|---|---|---|
| N1 | neon | minor | Взаимоблокировка при встречном переносе валют двух неиспользуемых основных видов цен (блокируется только новая валюта) | Принято в журнал, в срезе не исправляется: окно узкое (оба вида цен основные и без единой ссылки), а исправление требует блокировать пару валют в отсортированном порядке. Кандидат на следующий срез |
| N2 | neon | minor | Интеграционно не покрыты `ErrNoRows → TRADE_UNKNOWN_PRICE_TYPE` и `PUT` установки цен; снятие пометки не проверено при другом основном | Принято в журнал. Ветки доказаны модульными тестами на заглушке, а снятие пометки при другом основном не может нарушить индекс: признак снят триггером при пометке |
| N3 | neon | minor | После замены индекса FK `reg_item_prices.item_id` остался без индекса | **Исправлено Lead**: `idx_reg_item_prices_item (item_id)` в `00004` |
| N4 | neon | minor | `make check-configurations` нет в gates (`tooling_gap`) | Lead прогнал вручную: зелёное (`none`, `crypto`, `trade`, `automotive`). Шаг в `bin/gates` — отдельная правка инструмента |
| N5 / L1 | neon, lead | nit | Комментарий `BaseVersion` «2.0», `docs/automotive/README.md`, описание демо-сида | **Исправлено Lead** |
| N6 | neon | nit | Doc-комментарий `customer_order.BeforeSave` без `ApplyPriceType` | **Исправлено Lead** |
| L2 | lead | minor | Нет doc-комментариев у публичного API `price_type` | **Исправлено Lead** |
| L3 | lead | minor | `configurePriceTypeHooks` читает сохранённый документ целиком ради одной колонки | Принято в журнал, оптимизация вне среза |

После правок Lead: `go build`, `go vet`, `go test -short ./configurations/...`, `golangci-lint`, интеграционные тесты среза и `make check-configurations` — зелёные.

## Решение
Принятых `blocker`/`major` нет — срез `approved`.
