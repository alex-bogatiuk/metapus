# 007 — ревью, цикл 1

Gates: зелёные (`gates-r1.log`) · Интеграционные: 35 PASS в 6 строках, FAIL/SKIP нет · Покрытие: `coverage-r1.txt` (4 строки — давняя ветка ошибки `Finish`) · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Astra: `astra-review-1.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1–3, 5–13 | как в отчёте Sol (`sol-r1.md`) | да |
| 4 | `TestRateWorkerKeepsTheRetryAfterOfAnExhaustedPool`, `TestRateWorkerReportsAMissingPool` | частично: при полном попадании в общий кэш недоступный пул даёт `succeeded` (N1), выключенный пул диагностируется как ошибка CoinGecko (N2) |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | astra | major | executor_error | `rate_feed/coingecko.go:88` | полное попадание в общий кэш засчитывает котировки без проверки пула: выключенный аккаунт — `succeeded`, `last_success_at` обновлён | принято, исправил Lead (разрешение пользователя): поле `ready` фетчера, только при полном попадании; воркер передаёт `Runtime.Select` того же пула. Проверка до каждой загрузки отклонена: `Select` берёт пробную аренду восстанавливающегося аккаунта на 30 с, и транспорт после неё аккаунт не выбрал бы |
| N2 | astra | minor | executor_error | `rate_feed/coingecko.go:202` | выключенный пул: `Select` даёт ошибку валидации, транспорт — `ErrUnavailable`, а фетчер пишет «не удалось получить ответ CoinGecko» | принято, исправил Lead: `poolFailure` распознаёт `PoolUnavailableError` и `ErrUnavailable`, сообщение «пул аккаунтов CoinGecko отсутствует или недоступен» |
| N3 | astra | minor | executor_error | `docs/systems/exchange-rates.md:15` | путь «Деньги → …» не совпадает с навигацией | принято, исправил Lead: «Справочники → Финансы и валюты → …» в `exchange-rates.md` (шаги 2, 4, 6) и `exchange-rates-design.md` (строки 9, 106) по `frontend/lib/navigation.ts:105-129` |
| L1 | lead | minor | executor_error | `rate_feed/coingecko.go:117` | частичное попадание при недоступном пуле засчитывало котировки кэша (статус `partial`) | исправил Lead: кэш засчитывается, только если пул ответил в этой попытке |
| N4 | astra | nit | pre_existing | `frontend/lib/navigation.ts:161` | ключевое слово `binance` у «Источников курсов» | принято, исправил Lead |

Тест N1/N2: `TestRateWorkerFailsOnAnUnusablePoolEvenWhenTheCacheAnswers` — тёплый кэш + выключенный аккаунт, тёплый кэш + выключенный пул, холодный кэш + выключенный пул; ноль новых HTTP-вызовов, `failed`, диагностика пула, прежний `last_success_at`. Мутации: без `ready` падают оба тёплых случая, без ветки `ErrUnavailable` — холодный.

## Итог
На доработку: N1, N2, N3, N4, L1 (выполнено Lead) · Статус: rework → цикл 2 (gates и ревью Astra по дельте)
