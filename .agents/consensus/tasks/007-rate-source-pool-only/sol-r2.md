# 007 — ход 2 (выполнил Lead)

Sol не вызывался: правки по ревью цикла 1 внёс Lead с разрешения пользователя.

| Замечание | Что изменено |
|---|---|
| N1 | `CoinGeckoFetcher.ready` вызывается только при полном попадании в кэш; ошибка — котировки отброшены, `provider_error` по каждой паре, `RetryAt` пула. `Worker.fetchWithPool` задаёт `ready` через `Runtime.Select` того же пула и слота `default` |
| L1 (Lead, найдено при исправлении N1) | частичное попадание: котировки кэша копятся отдельно и засчитываются, только если пул в этой попытке ответил (`served`). Если пакет не ушёл из-за пула (`poolDown`), пары из кэша получают ту же диагностику пула |
| N2 | `poolFailure` — общий разбор `PoolUnavailableError` и `integrationhttp.ErrUnavailable` для запроса и для `ready` |
| N3 | путь «Справочники → Финансы и валюты → …» в `docs/systems/exchange-rates.md`, `exchange-rates-design.md` |
| N4 | `binance` убран из `keywords` команды `nav:rate-sources` |

Тест: `TestRateWorkerFailsOnAnUnusablePoolEvenWhenTheCacheAnswers` (четыре случая, включая частичное попадание) (попадает под `-run ^TestRateWorker` из `integration`), мутации подтверждены. Критерий 4 матрицы теперь доказывают он и прежние тесты воркера.
