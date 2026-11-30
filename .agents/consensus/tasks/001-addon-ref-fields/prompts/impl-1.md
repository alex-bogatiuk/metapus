# Задача 001 — реализация

Реализуй согласованную спецификацию `.agents/consensus/tasks/001-addon-ref-fields/spec.md` целиком. Контекст решений и почему они такие — `.agents/consensus/tasks/001-addon-ref-fields/design-discussion.md`.

Окружение:
- Одноразовый Postgres для интеграционных тестов уже запущен: `postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable` (контейнер `metapus-it-pg`, в нём только тестовые базы). Docker сам не запускай.
- `encoding/json` вне `internal/core/json` запрещён архитектурным тестом.
- Фронтенд: `cd frontend && npx tsc --noEmit && npm run lint`.

Перед отчётом прогони все команды из раздела «Проверки» спецификации и добейся зелёного результата. Отчёт — по формату из твоей роли; в «Проверках» укажи каждую команду и её итог.
