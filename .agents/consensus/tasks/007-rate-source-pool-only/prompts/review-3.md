# Задача 007, ревью, цикл 3 (последний по регламенту)

Замечания цикла 2 исправил Lead. Сводка цикла 2 — `.agents/consensus/tasks/007-rate-source-pool-only/review-r2.md` (твои N1–N3 там — A2-N1…A2-N3). Отчёт хода — `sol-r3.md` (писал Lead) — материал для проверки, не истина.

Материал:
- дельта: `.agents/consensus/tasks/007-rate-source-pool-only/diff-r3-delta.patch` — основной;
- полный diff `diff-r3.patch`; рабочее дерево содержит те же изменения;
- `gates-r3.log`, `integration-r3.log`, `coverage-r3.txt`, `review-r3-lead.md`.

Lead сменил подход. Учёт «пул ответил в этой попытке» удалён. Пул проверяется в начале каждой попытки новым `integration_repo.Runtime.Available`: это чтение без записи с общими с `Select` правилами (`pick`). При отказе кэш не засчитывается. При годном пуле кэш засчитывается, как до задачи.

Что проверить:
1. Закрыты ли A2-N1…A2-N3 и доказывают ли это `TestRateWorkerChecksThePoolWithoutTakingItsAccount`, `TestRateWorkerKeepsCachedQuotesWhenTheProviderThrottles` и `TestCoinGeckoNamesThePoolWhenNoRequestLeft`.
2. Рефакторинг `Select` в `internal/infrastructure/storage/postgres/integration_repo/runtime.go`: эквивалентен ли он прежнему построчно (сравни с `HEAD`). Особое внимание: ручной период, захват пробной аренды, `quotaPeriod(&a)`, состав `Selection`.
3. Расходится ли `Available` с `Select` в каком-либо случае. Например: аккаунт с занятой арендой, отсутствующая строка `sys_integration_pool_state`, выключенный пул.
4. Остаточный риск из `review-r3-lead.md` (пул стал недоступен между проверкой и запросом) — приемлем ли он.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, …
