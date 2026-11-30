# Доработка задачи 001, цикл 2

Твой прошлый ход прервал лимит подписки на финальных проверках, отчёта не было. Работа в дереве цела. Gates и интеграционные тесты главный архитектор прогнал сам, всё зелёное.

Два архитектора отревьюили реализацию (`.agents/consensus/tasks/001-addon-ref-fields/review-r1.md`). На доработку два замечания:

**N1 (major), `internal/infrastructure/storage/postgres/extension_repo/table.go` → `writeError`.** В ветке `postgres.IsForeignKeyViolation(err)` используется `pgErr.Detail` без проверки `pgErr != nil`. `IsForeignKeyViolation` смотрит на подстроку «23503» в `err.Error()`, а `pgErr` заполняется лишь побочно в проверке `23514` выше. Ошибка не типа `PgError` с «23503» в тексте приведёт к панике, а перестановка веток сломает FK-ошибки.
Исправь: извлекай `*pgconn.PgError` явно (`errors.As`) именно в FK-ветке и разбирай `Detail` только при успехе; без `PgError` — `INVALID_REFERENCE` по `ExtractForeignKeyField` или без `details.field`. Добавь unit-тест `extension_repo` на `writeError`: именованный FK (колонка из `Detail`), типовой FK, обёрнутая ошибка не типа `PgError` с «23503» (без паники).

**N4 (major), `cmd/scaffold/extension_integration_test.go`, `TestExtensionReferences`.** Документ перепроводится с `brandId: null` до `PlanDeletion`/`DeleteMarked`, поэтому путь «проведённый документ ссылается на справочник через расширение» в удалении помеченных не проверен. Это новый код: `ownerColumn = "id"` и чтение `posted` шапки в `incomingQuery`. Критерий 6 требует его явно.
Исправь тест: пока проведённый документ ещё ссылается на бренд через расширение, `PlanDeletion` помеченного бренда показывает блокирующий источник — этот документ с признаком «проведён». Затем помеченный непроведённый документ со ссылкой через расширение удаляется в `DeleteMarked` вместе с брендом.

Ничего сверх этого не меняй. Затем прогони:
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/... ./internal/infrastructure/storage/postgres/...
golangci-lint run ./internal/... ./cmd/...
METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable go test -tags integration -p=1 -count=1 -run Extension ./cmd/scaffold/...
```
Отчёт — по формату роли. Включи в него и то, что сделано в цикле 1: краткий список по файлам, ведь отчёта тогда не было. И сопоставь: N1 → что сделано, N4 → что сделано.
