Реализуй `.agents/consensus/tasks/017-catalog-lock/spec.md` (статус agreed; решения и опыт — в `design-discussion.md`).

Начальное состояние — `main` с коммитом 1eb970d7: в нём `price_type.BeforeSave` блокирует пару валют (`lockMains`, `Reader.Currency`, 409), а срез это заменяет.

Postgres для интеграционных тестов: `METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable`. Аргументы интеграционных тестов среза — в `.agents/consensus/tasks/017-catalog-lock/integration`.

Отчёт — в `.agents/consensus/tasks/017-catalog-lock/sol-r1.md`: что сделано, матрица «критерий → тест → ключевая проверка», опыты без механизма (overlay) для критериев 3 и 8 с командой и выводом, отступления от спецификации и вопросы.
