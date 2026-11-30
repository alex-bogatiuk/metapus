## Сделано

- **N1 →** В `extension_repo/table.go` ветка FK сама извлекает `*pgconn.PgError` через `errors.As`. `table_test.go` проверяет именованный FK, типовой FK и обёрнутую текстовую ошибку с `23503`. Во всех трёх случаях возвращается `INVALID_REFERENCE`.
- **N4 →** В `cmd/scaffold/extension_integration_test.go` план удаления показывает проведённый документ в `BlockedBy` с `SourcePosted = true`. После отмены проведения и пометки документ со ссылкой через расширение удаляется вместе с брендом.
- **Цикл 1.** В `v1/auto_*.go`, `httpvalue/optional_id.go` и `contracts/generator.go` добавлены регистрация ссылок на справочники, представления в ответах и XLSX, импорт, FLS и очистка через `null`. Пропуск поля сохраняет ссылку.
- В `metadata/registry.go`, `postgres/ref_*`, `extension_repo` и `filter/builder.go` добавлены метаданные колонок надстройки, поиск ссылок, удаление помеченных с учётом самоссылок и фильтрация объектов без строки расширения.
- В `auto-form.tsx` и `http-contracts.ts` проверена отправка `null`. Обновлены архитектурные документы, правила миграций и комментарии моделей «Автобизнеса».

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошло.
- `go test -short ./internal/architecture/... ./internal/infrastructure/storage/postgres/...` — прошло, включая новый тест `extension_repo`.
- `golangci-lint run ./internal/... ./cmd/...` — 0 замечаний.
- `METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable go test -tags integration -p=1 -count=1 -run Extension ./cmd/scaffold/...` — прошло на PostgreSQL.
- В цикле 1 прошли `go run ./cmd/http-contracts -check` и `cd frontend && npx tsc --noEmit && npm run lint`. В прогоне Lead прошли 222 unit-теста и 6 браузерных тестов. ESLint сообщил одно предупреждение о зависимости `basisSource`.

## Отступления

- В цикле 2 — нет. В цикле 1 тестовый стенд получил поддержку `METAPUS_TEST_ADMIN_DSN` для команды из спецификации. Объединение фронтенд-контрактов переведено на `jsonObjectSchema` для устранения ошибки ESLint.
- В дереве с начала цикла 2 присутствует сгенерированное Next.js изменение `frontend/next-env.d.ts`.

## Вопросы к архитекторам

- Нет.