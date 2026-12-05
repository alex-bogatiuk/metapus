# 007 — ревью, цикл 3 (последний по регламенту)

Gates: зелёные (`gates-r3.log`) · Интеграционные: 45 PASS, FAIL/SKIP нет · Покрытие: `coverage-r3.txt` (перенесённые из `Select` ветки ошибок и ручного периода) · Diff: `diff-r3.patch` (дельта: `diff-r3-delta.patch`) · Ревью Lead: `review-r3-lead.md` · Astra: `astra-review-3.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1–2, 5–13 | как в цикле 1 | да |
| 3 | `TestRateWorkerKeepsCachedQuotesWhenTheProviderThrottles` | да |
| 4 | `TestRateWorkerChecksThePoolWithoutTakingItsAccount`, `TestRateWorkerFailsOnAnUnusablePool…` | да, кроме трёх случаев ниже |

A2-N1…A2-N3 Astra подтверждает. Эквивалентность `Select` до и после рефакторинга подтверждена сверкой с `HEAD`.

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| A3-N1 | astra | major | executor_error | `integration_repo/runtime.go:106` | без строки состояния пула `Available` начинает с позиции 0, а `Select` — с `DEFAULT -1`: при нечитаемом втором аккаунте проверка отказывает, хотя выбор прошёл бы | принято, исправил Lead: `pos := -1`. Тест `TestRateWorkerChecksAFreshPoolFromItsFirstAccount`; мутация `pos := 0` его роняет |
| A3-N2 | astra | major | executor_error | `integration_repo/runtime.go:102` | пул, курсор и аккаунты читаются без общего снимка | принято, исправил Lead: `Available` в транзакции `REPEATABLE READ READ ONLY`. Детерминированного теста нет: без тестовой точки внутри функции чередование не воспроизвести. Гарантию одного снимка на транзакцию даёт PostgreSQL |
| A3-N3 | astra | major | executor_error | `rate_feed/worker.go:105` | `Available` выполнялся до запуска продления аренды и без `workCtx` | принято, исправил Lead: проверка внутри периода продления с `workCtx`, горутина продления останавливается и ожидается на любом выходе. Теста нет: интервал продления 30 с |

## Итог
Принятые major после последнего цикла исправлены Lead. Тест есть только у A3-N1. Статус: решение пользователя — принять (коммит) или четвёртый цикл ревью Astra вне регламента.
