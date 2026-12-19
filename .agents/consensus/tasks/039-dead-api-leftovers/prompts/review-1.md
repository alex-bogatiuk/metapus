Ревью цикла 1 задачи `.agents/consensus/tasks/039-dead-api-leftovers`.

- Спецификация (agreed, раунд 2): `spec.md`; история решений — `design-discussion.md`.
- Полный diff: `diff-r1.patch`; отчёт Sol: `sol-r1.md`; покрытие изменённых строк: `coverage-r1.txt`; лог gates: `gates-r1.log` (зелёный; первый прогон `gates-r1-first.log` был красным по линтеру).

Проверь реализацию по критериям A1–D5 и по сквозным механизмам из spec: открой каждый тест матрицы. Особо: (1) архитектурный тест `internal/architecture/json_duration_test.go` — нет ли пропусков или ложных срабатываний, которые сломают его на реальном коде позже; (2) нет ли в основном модуле кода, который маршалит структуры, потерявшие json-теги (`crypto.NetworkPolicy`, `ExternalResourcePolicy`, `ExternalResourceCapabilities`), — такой путь теперь падал бы в рантайме; (3) точность текстов документации и CHANGELOG. Оцени по схеме review-verdict.
