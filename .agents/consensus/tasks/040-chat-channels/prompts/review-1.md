Ревью цикла 1 задачи `.agents/consensus/tasks/040-chat-channels`.

- Спецификация (agreed, раунд 1): `spec.md`; решения по твоим возражениям — `design-discussion.md`.
- Полный diff: `diff-r1.patch`; отчёт Sol: `sol-r1.md`; покрытие изменённых строк: `coverage-r1.txt`; лог gates: `gates-r1.log` (зелёный, включая интеграционные тесты и e2e: критерий F1, который Sol не смог прогнать в песочнице, прошёл здесь).

Проверь реализацию по критериям S1–F2 и по сквозным механизмам из spec: открой каждый тест матрицы. Особо: (1) `urlsafe.ParseInternalHosts` и `resolveURL` — можно ли администратору тенанта обойти список или достать loopback, link-local, адреса метаданных; (2) `http.go` — секрет в тексте ошибок, бюджет ожидания 429, тело повтора; (3) `SettingsService` — блокировка `FOR SHARE`, запись канала и аккаунта; (4) формы `accounts-tab.tsx`, `channels-tab.tsx`, `config-fields.tsx` — потеря или порча настроек при правке. Оцени по схеме review-verdict.
