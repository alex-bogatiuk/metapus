Реализуй `.agents/consensus/tasks/029-typed-ref-queries/spec.md` (редакция 3, статус agreed).

Обсуждение проекта и причины решений — `.agents/consensus/tasks/029-typed-ref-queries/design-discussion.md`. Механизм составной ссылки, на котором строится срез, — `.agents/consensus/tasks/028-composite-refs/spec.md` (закоммичен).

Правила: `AGENTS.md`/`.agents/rules/GLOBAL.md`, MVP без слоёв совместимости. Интеграционные тесты — на одноразовом Postgres `:55432` (`METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable`), аргументы — файл `integration` задачи; браузерные сценарии — файл `e2e`. Не коммить.

В конце напиши отчёт с матрицей «критерий приёмки → тест → ключевая проверка», списком мест, где `filter.Resolve`/`BuildConditions` вызываются вне репозиториев списков, и всем, что отличается от спецификации, с причиной.
