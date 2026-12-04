# Задача 006, ревью, цикл 2

Исполнитель доработал реализацию по замечаниям цикла 1. Сводка цикла 1 с решениями — `.agents/consensus/tasks/006-migration-history-cleanup/review-r1.md` (твои N1–N6 там — A-N1…A-N6; L1, L2 — замечания Lead). A-N6 и L2 Lead исправил сам: `.agents/consensus/bin/gates` всегда работает с кластером `metapus-it-pg`, в `integration` добавлена строка теста курсов.

Материал:
- дельта цикла 2: `.agents/consensus/tasks/006-migration-history-cleanup/diff-r2-delta.patch` — основной материал;
- полный diff от `HEAD`: `diff-r2.patch` — для контекста; рабочее дерево содержит те же изменения;
- отчёт исполнителя `sol-r2.md` — материал для проверки, не истина;
- `gates-r2.log`, `integration-r2.log`, `coverage-r2.txt`.

Что проверить:
1. Каждое замечание цикла 1: исправлено ли целиком и доказывает ли это названный тест.
2. Новая блокировка в `internal/infrastructure/storage/postgres/migration/runner.go` (`Run`, `openTenantDB`, `lockTenantMigrations`, `ensureHistory`): держится ли она от проверки историй до последнего шага; не может ли goose или другой шаг взять второе соединение или потерять сессию незаметно; нет ли самоблокировки с `pg_advisory_xact_lock` того же ключа внутри SQL-миграций; освобождается ли блокировка при ошибке.
3. Не сломала ли доработка то, что в цикле 1 было верно.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, …
