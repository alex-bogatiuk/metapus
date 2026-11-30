Реализуй спецификацию `.agents/consensus/tasks/002-addon-line-fields/spec.md` (статус agreed). Почему решения такие — `design-discussion.md` в той же папке.

Интеграционные тесты — на одноразовом Postgres: `METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable`, команда — в разделе «Проверки». Имена новых интеграционных тестов должны попадать под `-run 'Extension|Automotive'`.

В отчёте обязательно — матрица «критерий → тест → ключевая проверка» по всем критериям (1–11 и 5a) и список маршрутов документа, которые получили контракт расширения.
