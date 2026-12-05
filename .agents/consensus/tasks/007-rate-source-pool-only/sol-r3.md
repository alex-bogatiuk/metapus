# 007 — ход 3 (выполнил Lead)

Sol не вызывался: правки по ревью цикла 2 внёс Lead.

| Замечание | Что изменено |
|---|---|
| A2-N1 | `integration_repo.Runtime.Available` — проверка пула без записи. `Select` разобран на `definition`, `loadPool`, `loadCandidates`, `startIndex`, `pick`. `pick` с функцией захвата пробной аренды — для `Select`, с nil — для `Available` (свободная аренда считается годной). Правила пригодности и `RetryAt` общие |
| A2-N2, A2-N3 | из `CoinGeckoFetcher` удалены `ready`, `served`, `poolDown`. `Worker.fetchWithPool` вызывает `Available` до сетевой работы; при отказе — `CoinGeckoFetcher.PoolUnavailable`: все пары `provider_error` с диагностикой пула, `RetryAt` пула, кэш не засчитывается. При годном пуле кэш засчитывается, как до задачи |
| документ | `exchange-rates-design.md` §«Получение»: проверка пула чтением и судьба кэша |

Тесты: `TestRateWorkerChecksThePoolWithoutTakingItsAccount`, `TestRateWorkerKeepsCachedQuotesWhenTheProviderThrottles`, `TestCoinGeckoNamesThePoolWhenNoRequestLeft`; прежние тесты воркера и `integration_repo` зелёные. Мутации подтверждены (см. `review-r2.md`).
