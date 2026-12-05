# Задача 007, ревью, цикл 2

Замечания цикла 1 исправил Lead (Sol не вызывался). Сводка цикла 1 с решениями — `.agents/consensus/tasks/007-rate-source-pool-only/review-r1.md`; твои N1–N4 там под теми же номерами. Отчёт хода — `sol-r2.md` (его писал Lead) — материал для проверки, не истина.

Материал:
- дельта цикла 2: `.agents/consensus/tasks/007-rate-source-pool-only/diff-r2-delta.patch` — основной материал;
- полный diff от `HEAD`: `diff-r2.patch` — для контекста; рабочее дерево содержит те же изменения;
- `gates-r2.log`, `integration-r2.log`, `coverage-r2.txt`.

Что проверить:
1. Каждое замечание цикла 1: исправлено ли целиком и доказывает ли это `TestRateWorkerFailsOnAnUnusablePoolEvenWhenTheCacheAnswers`.
2. Выбор Lead для N1: проверка пула (`CoinGeckoFetcher.ready` → `integration_repo.Runtime.Select`) выполняется только при полном попадании в кэш, а не перед каждой загрузкой. Обоснование — `Select` берёт пробную аренду восстанавливающегося аккаунта (`probe_lease_until`, 30 с), и повторный `Select` транспорта её бы не прошёл. Проверь это по `internal/infrastructure/storage/postgres/integration_repo/runtime.go` и `internal/infrastructure/integrations/transport.go`. Проверь и побочные эффекты `Select` на полном попадании: смена текущего аккаунта, аренда без последующего запроса.
3. Частичное попадание (L1 в `sol-r2.md`): часть пар из кэша, часть через транспорт с недоступным пулом. Lead сделал так: котировки кэша засчитываются, только если пул ответил в этой попытке. Верно ли это и для отмены, ошибок HTTP и нескольких пакетов.
4. Не сломала ли доработка то, что в цикле 1 было верно.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, …
