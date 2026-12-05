# 007 — ревью Lead, цикл 3

Дельта — правки Lead по A2-N1…N3. Сверка:
- `pick` повторяет тело прежнего цикла `Select` построчно; единственное отличие — захват аренды через `claimProbe` (nil в `Available`). `quotaPeriod(&a)` по-прежнему меняет копию `a`, она возвращается в `picked.candidate.account`, поэтому `Selection` собирается из тех же значений.
- `Available` не пишет: нет `INSERT … pool_state`, нет `FOR UPDATE`, нет `UPDATE`. Состояние пула без строки (`ErrNoRows`) даёт курсор по умолчанию, как у `Select` после `INSERT`.
- Мутации: `Select` вместо `Available` роняет `TestRateWorkerChecksThePoolWithoutTakingItsAccount`; без проверки пула падает `TestRateWorkerFailsOnAnUnusablePool…`.
- `coverage-r3.txt`: 46 строк без покрытия в `integration_repo/runtime.go` — ветки ошибок БД, ручного периода (`ManualPeriod`), отсутствующего ключа слота, перенесённые из `Select` без изменений; в `worker.go:89-92` — давняя ветка `Finish`.

Остаточный риск, принятый осознанно: пул может стать недоступен между `Available` и запросом; тогда пары без кэша получают ошибку пула, кэш засчитывается (пул был годен в начале попытки).

Новых замечаний нет.
