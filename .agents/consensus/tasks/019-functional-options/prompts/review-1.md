# Задача 019, ревью, цикл 1

Проверь реализацию среза 019 «Функциональные опции» по согласованной спецификации.

Материалы:
- спецификация: `.agents/consensus/tasks/019-functional-options/spec.md`; решения раунда 1 — `design-discussion.md`; твои замечания проектирования — `neon-design-1.json`;
- полный diff от HEAD, включая новые файлы: `.agents/consensus/tasks/019-functional-options/diff-r1.patch`;
- отчёт исполнителя с матрицей критериев: `sol-r1.md`;
- строки без покрытия: `coverage-r1.txt`; gates зелёные: `gates-r1.log`, `integration-r1.log`.

Читай изменённые функции целиком в рабочем дереве. Проверь:
1. Каждый критерий приёмки: тест доказывает утверждение во всех названных состояниях, детерминированно и без зависаний. Открой каждый тест: `internal/domain/options/*_test.go`, `internal/infrastructure/http/v1/options_test.go`, `cmd/scaffold/options_integration_test.go` и изменения `main_integration_test.go`, `internal/infrastructure/storage/postgres/options_repo_integration_test.go`, `internal/configuration/stack_test.go`, `none/service_routes_test.go`, `handlers/metadata_test.go`.
2. Домен `internal/domain/options`: `Effective`, порядок `Service.Set` (п. 7 спецификации), события, граничные случаи цепочек.
3. Платформа: `v1/options.go`, `auto_registration.go` (хук, приоритет, версия), `basis.go`, `auto_import.go`, `points.go` (закрытие объявлений), `options_repo.go` (блокировка, READ COMMITTED, проверка `Set`), миграция и `ExpectedSchemaVersion`, обработчик и порядок middleware, контракты `contracts/system.go`, метаданные.
4. Документация и SDK 5.5.0.

Замечания Lead (без тебя) — `review-r1-lead.md`; не читай его до своего вывода.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, …; у каждого — файл, строка, тяжесть и причина (`spec_gap`, `executor_error`, `design_change`, `pre_existing`, `tooling_gap`).
