# Задача 007, ревью, цикл 1

Проверь реализацию спецификации `.agents/consensus/tasks/007-rate-source-pool-only/spec.md`. Спецификация согласована с тобой в раунде 1, ответы — `design-discussion.md`.

Материал:
- полный diff от `HEAD`: `.agents/consensus/tasks/007-rate-source-pool-only/diff-r1.patch`; рабочее дерево содержит те же изменения;
- отчёт исполнителя `sol-r1.md` — материал для проверки, не истина;
- `gates-r1.log`, `integration-r1.log`, `coverage-r1.txt`.

Lead сам исправил строки скилла `.agents/skills/metapus-architecture/SKILL.md:98` и `references/boundaries.md:92`. Они входят в diff.

Что проверить:
1. Каждый критерий приёмки: открой названный тест и реши, доказывает ли он критерий целиком.
2. Код: `rate_feed/worker.go`, `coingecko.go`, `dto/rate_source.go` (`OptionalID`), `catalog_repo/rate_source.go`, `register_repo/exchange_rate.go`, `crypto_integration_repo/import.go` (сверка сопоставлений), миграция, фронтенд (`rate-source-form`, `settings-registry`, тесты).
3. Остатки ключа источника и удалённых символов в коде, документах и шаблонах.
4. Не сломано ли соседнее: импорт RPC, транспорт интеграций, история курсов, Portal.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, …
