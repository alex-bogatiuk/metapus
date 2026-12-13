# Ревью, цикл 1: задача 025

Проверь реализацию по согласованной спецификации `.agents/consensus/tasks/025-trade-money/spec.md` (решения — `design-discussion.md`).

Материал:
- полный diff от HEAD: `.agents/consensus/tasks/025-trade-money/diff-r1.patch`. Файл `cmd/scaffold/register_import_measure_integration_test.go` в нём — чужая правка, к срезу не относится, не ревьюй его;
- отчёт исполнителя: `.agents/consensus/tasks/025-trade-money/sol-r1.md` — это материал для проверки, а не истина: открой каждый тест матрицы и проверь, что он доказывает критерий целиком;
- изменённые строки без покрытия: `.agents/consensus/tasks/025-trade-money/coverage-r1.txt`;
- лог автоматических проверок: `.agents/consensus/tasks/025-trade-money/gates-r1.log` (всё зелёное, включая интеграционные и браузерные).

Читай изменённые функции целиком в рабочем дереве, а не только куски diff. Особое внимание: `configurations/trade/domain/payments/`, `configurations/trade/content/money.go`, `settlement_parties.go`, `payments_repo`, миграция `db/configuration/trade/00006_trade_money.sql`, платформенные правки `internal/configuration/http_contracts.go` и `frontend/components/shared/auto-form.tsx` (касается всех документов), `configurations/trade/content/payments_integration_test.go`, `frontend/tests/money-currency-scale.spec.ts`.

Ответ — JSON по схеме. Замечания уровня blocker/major — только если срез некорректен или не выполняет критерий спецификации.
