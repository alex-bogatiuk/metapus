Ревью цикла 1 задачи `.agents/consensus/tasks/026-document-idempotency/spec.md` (статус agreed, обсуждение — `design-discussion.md`).

Материалы:
- Полный diff от HEAD: `diff-r1.patch`. Изменения файла `cmd/scaffold/register_import_measure_integration_test.go` — чужая незакоммиченная правка, к срезу она не относится, не ревьюй её.
- Отчёт исполнителя: `sol-r1.md`. Это материал для проверки, а не истина.
- Изменённые строки без покрытия: `coverage-r1.txt`. Логи gates: `gates-r1.log`, `integration-r1.log` (все зелёные).

Проверь:
1. Выполнен ли каждый пункт «Что входит» и каждый из 13 критериев. Открой каждый тест матрицы и проверь, что он утверждает заявленное, а не проходит при неверной логике.
2. Изменённые функции целиком: `middleware/idempotency.go`, `route_helpers.go`, `handlers/document_presenter.go`, `handlers/document.go`.
3. Регрессии для справочников, treasury и CryptoInvoice.

Ответ — по схеме review-verdict. Для каждого замечания укажи файл и строку и опиши сценарий воспроизведения.
