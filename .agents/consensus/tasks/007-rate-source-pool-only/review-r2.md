# 007 — ревью, цикл 2

Gates: зелёные (`gates-r2.log`) · Интеграционные: 40 PASS, FAIL/SKIP нет · Покрытие: `coverage-r2.txt` (4 строки — давняя ветка `Finish`) · Diff: `diff-r2.patch` (дельта: `diff-r2-delta.patch`) · Ревью Lead: `review-r2-lead.md` · Astra: `astra-review-2.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1–2, 5–13 | как в цикле 1 | да |
| 3 | `TestRateWorkerReloadsConfigurationAndPreservesPartialResults` | частично: частичный кэш + 429 терял годную котировку (A2-N3) |
| 4 | `TestRateWorkerFailsOnAnUnusablePoolEvenWhenTheCacheAnswers` | да для отказа; проверка через `Select` занимала аккаунт (A2-N1) |

Цикл 1: N2, N3, N4 Astra подтверждает; N1 и L1 — нет (ниже).

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| A2-N1 | astra | major | executor_error | `rate_feed/worker.go:132` | `ready` через `Runtime.Select` занимает пробную аренду восстанавливающегося аккаунта и может сдвинуть курсор пула без запроса | принято, исправил Lead: `Runtime.Available` — та же проверка без записи (общая `pick`, `loadPool`, `loadCandidates`, `startIndex`; `Select` передаёт захват аренды, `Available` — nil) |
| A2-N2 | astra | major | executor_error | `rate_feed/coingecko.go:192` | отмена до первого пакета и локальный отказ до отправки засчитывают кэш вопреки L1 | принято через смену правила: учёт `served`/`poolDown` удалён. Пул проверяется `Available` в начале каждой попытки; при годном пуле кэш засчитывается всегда, как до задачи. Отмена и локальный отказ — не свидетельство против пула |
| A2-N3 | astra | major | executor_error | `rate_feed/coingecko.go:132` | 429 при одном аккаунте даёт после повтора `PoolUnavailableError`, и `poolDown` отбрасывал годную котировку из кэша | принято, снято той же сменой правила |

Тесты: `TestRateWorkerChecksThePoolWithoutTakingItsAccount` (тёплый кэш, единственный аккаунт после исчерпания: курсор, `selection_version` и `probe_lease_until` не меняются, следующий запрос доходит до транспорта), `TestRateWorkerKeepsCachedQuotesWhenTheProviderThrottles` (тёплая и холодная пара, 429 с `Retry-After: 1800`: один новый вызов, `partial`, одна котировка, отсрочка 30 минут), `TestCoinGeckoNamesThePoolWhenNoRequestLeft` (диагностика пула, unit). Мутации: `Select` вместо `Available` роняет первый; без проверки пула — `TestRateWorkerFailsOnAnUnusablePool…`. Пакет `integration_repo` добавлен в `integration` gates.

## Итог
На доработку: A2-N1, A2-N2, A2-N3 (выполнено Lead) · Статус: rework → цикл 3, последний по регламенту
