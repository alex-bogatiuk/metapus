# 016 — ревью Lead, цикл 2 (до чтения Neon)

Дельта: `diff-r2-delta.patch` (7 файлов). Шесть из них — правки Lead цикла 1 (документация, комментарии, текст ошибки). Код Sol — только подтест `currency_update_waits_for_contract_commit`. Его я прочитал целиком.

## N2 — закрыто
- Точка остановки — тестовый триггер `BEFORE INSERT ON cat_contracts` с `pg_advisory_xact_lock`. Он срабатывает после всех `BeforeCreate`, в том числе после `BeforeWrite` расширения с `Get ... FOR SHARE`, и до вставки `cat_contracts__trade`. Значит, `FOR KEY SHARE` внешнего ключа ещё не взят, и `PUT ... FOR UPDATE` может ждать только `FOR SHARE`. Выбор обоснован: `Configure` ставит хуки раньше хуков расширений (`AutoCatalog.Build` — `configure` перед `installExtensions`), поэтому хук `Configure` сработал бы до `BeforeWrite`.
- Ожидание проверено через `pg_blocking_pids` по PID транзакции `POST`. После снятия паузы проверены 201, сохранённый вид цен и 422 `TRADE_PRICE_TYPE_CURRENCY_LOCKED`.
- Опыт Sol через `go test -overlay` без `FOR SHARE`: подтест падает на ожидании (`Condition never satisfied`). Критерий 6 доказан.
- Повиснуть тест не может: общий таймаут 15 с, ожидания по 5 с. `defer` в порядке LIFO откатывает транзакцию-затвор раньше `cancel` и `requests.Wait`.

## Замечания
| # | Тяжесть | Место | Замечание |
|---|---|---|---|
| L5 | nit | `contract_price_type_integration_test.go:367` | Проверка «строки расширения ещё нет» в триггере всегда истинна: `cat_contracts__trade.id` ссылается на `cat_contracts(id)`, а заголовка ещё нет. Окно доказывает сама точка `BEFORE INSERT` на заголовке. Проверка не мешает, править не нужно |

Блокеров и major нет.
