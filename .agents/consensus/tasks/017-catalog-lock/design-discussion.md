# 017 — обсуждение спецификации

## Опыт Lead до раунда 1: рекомендательные блокировки PostgreSQL

```bash
#!/bin/bash
P="docker exec -i metapus-it-pg psql -U postgres -X -q -v ON_ERROR_STOP=1"
echo "== 1. savepoint rollback releases advisory xact lock?"
$P <<'SQL'
BEGIN;
SAVEPOINT s; SELECT pg_advisory_xact_lock(1, 42); ROLLBACK TO SAVEPOINT s;
SELECT count(*) AS held_after_rollback_to_savepoint FROM pg_locks WHERE locktype='advisory' AND pid=pg_backend_pid();
SAVEPOINT t; SELECT pg_advisory_xact_lock(1, 43); RELEASE SAVEPOINT t;
SELECT count(*) AS held_after_release FROM pg_locks WHERE locktype='advisory' AND pid=pg_backend_pid();
COMMIT;
SQL
echo "== 2. re-entrant: shared then exclusive in one session, no other holder"
$P <<'SQL'
BEGIN; SET LOCAL lock_timeout='1s';
SELECT pg_advisory_xact_lock_shared(1, 44); SELECT pg_advisory_xact_lock(1, 44); SELECT pg_advisory_xact_lock_shared(1, 44);
SELECT 'ok' AS reentrant; COMMIT;
SQL
echo "== 3. upgrade shared->exclusive while another session holds shared"
( $P <<'SQL'
BEGIN; SELECT pg_advisory_xact_lock_shared(1, 45); SELECT pg_sleep(3); COMMIT;
SQL
) &
sleep 1
$P <<'SQL'
BEGIN; SET LOCAL lock_timeout='1s';
SELECT pg_advisory_xact_lock_shared(1, 45);
SELECT pg_advisory_xact_lock(1, 45);
COMMIT;
SQL
echo "exit $?"
wait
echo "== 4. lock_timeout on advisory wait gives 55P03"
( $P <<'SQL'
BEGIN; SELECT pg_advisory_xact_lock(1, 46); SELECT pg_sleep(2); COMMIT;
SQL
) &
sleep 0.5
$P -v VERBOSITY=verbose <<'SQL' 2>&1 | grep -i "55P03\|ERROR"
\set VERBOSITY verbose
BEGIN; SELECT set_config('lock_timeout','300ms',true); SELECT pg_advisory_xact_lock(1, 46); COMMIT;
SQL
wait
```

Вывод:
```text
== 1. savepoint rollback releases advisory xact lock?
 held_after_rollback_to_savepoint 
                                0
 held_after_release 
                  1
== 2. re-entrant: shared then exclusive in one session, no other holder
 reentrant 
 ok
== 3. upgrade shared->exclusive while another session holds shared
ERROR:  canceling statement due to lock timeout
exit 3
== 4. lock_timeout on advisory wait gives 55P03
ERROR:  55P03: canceling statement due to lock timeout
```

1. `ROLLBACK TO SAVEPOINT` снимает блокировку (0), `RELEASE SAVEPOINT` — нет (1).
2. Повторный вход разделяемой и исключительной в одной сессии без чужих держателей не ждёт.
3. Повышение до исключительной при чужой разделяемой ждёт (здесь — `lock_timeout`).
4. Ожидание сверх `lock_timeout` — `55P03`.

## Раунд 1 — ответы Lead на замечания Neon (`neon-design-1.json`, `agree_with_changes`)

| # | Важность | Решение |
|---|---|---|
| N1 | blocker | **Принято.** Иерархия и блокировка справочника — один ключ: класс `0x4d485952` и oid таблицы, `LockHierarchy` через `LockCatalog` (п. 1). Опыт не нужен: AB-BA двух исключительных ключей на одной таблице очевиден, а объединение убирает его по построению |
| N2 | major | **Принято.** `price_type.Reader`/`Writer`, `trade` 4.0.0, `automotive.BaseVersion` 4.0.0, тест `automotive` в файлах (пп. 6–7) |
| N3 | major | **Принято вариантом Neon «разделяемая только для пакетного чтения».** `Get`/`Main` блокировку справочника не берут, только `FOR SHARE` строки. Разделяемую (`LockReads`) берёт лишь `contract_trade.BeforeWrite`: это хук, который работает в загрузке договоров. Заказы и установки цен держат одну строку вида цен, конвоя за ждущей записью вида цен у них нет, инверсии с `FOR SHARE` договора в хуках заказа тоже. Исправлена формулировка «ссылки друг на друга» → односторонняя; межсправочный порядок и ограничение «только для малых справочников» — в правиле (п. 8). Опыт трёх сессий не ставлю: вариант с разделяемой у каждого читателя отвергнут, а у договора порядок «разделяемая → `FOR SHARE` вида цен → строка договора» без обратного пути |
| N4 | major | **Принято.** Запись валюты платформы под `LockCatalog(currency)` (п. 5, критерий 9) |
| N5 | major | **Принято полностью.** `LockCatalogWithTimeout` в слое хранилища, не ослабляет меньший `lock_timeout`, возврат только при успехе, `ErrCatalogBusy`; код в `apperror`, нейтральный текст, без `Err` и с `logger.Warn`; прерывание цикла строк (пп. 1–3) |
| N6 | major | **Принято.** Критерии 1–4, 7, 8 переписаны: точки сохранения, `dryRun`, ошибочная первая строка, тестовый `importLockTimeout`, проверка `lock_timeout` при успехе, `pg_blocking_pids` + `pg_locks`, исходы обеих очерёдностей, пометка удаления |
| N7 | minor | **Принято.** `FOR SHARE` в `Main` |
| N8 | minor | **Принято.** Проверки READ COMMITTED, `CatalogKind`, таблицы; отказ от `SERIALIZABLE` в «Решениях»; реестр классов в `transactions.md` |
| N9 | minor | **Принято.** Таблица дополнена (иерархия, нумератор, выгрузка, `dryRun`, расширения, идемпотентность, наблюдаемость, сид). `lockMarked` и нумератор — в «Что не входит» и в журнал |

Несогласованных blocker/major нет; второй раунд не нужен. Статус спецификации — agreed.
