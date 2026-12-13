Ты — архитектор ERP в регламенте «Консенсус двух архитекторов». Оцени черновик спецификации платформенного среза `.agents/consensus/tasks/026-document-idempotency/spec.md` (идемпотентность команд документов).

Прочитай код:
- `internal/infrastructure/http/v1/middleware/idempotency.go`;
- `internal/application/command/executor.go`;
- `internal/infrastructure/storage/postgres/command_repository.go`;
- `internal/infrastructure/storage/postgres/tx_manager.go` (вложенные транзакции, `validateNestedOptions`, commit scope);
- `internal/infrastructure/http/v1/route_helpers.go` (`RegisterCatalogRoutes`, `RegisterDocumentRoutes`);
- `internal/infrastructure/http/v1/handlers/catalog_presenter.go`, `handlers/document.go`;
- `internal/domain/document_service.go` (`GetByID`, `Post`, `PostAndSave`, `UpdateAndRepost`, `SetDeletionMark`);
- `frontend/lib/api/core.ts` (`withStableMutationKey`, `shouldRetainMutationKey`);
- `configurations/crypto/infrastructure/http/cryptohttp/cryptohandlers/treasury_withdrawal.go`.

Документы: `docs/guide/04-request-lifecycle.md`, `docs/systems/transactions.md`, `docs/systems/posting-engine.md`.

Оцени по схеме design-verdict:
- верно ли выбраны охват маршрутов и исключения;
- безопасен ли повтор: доступ, FLS, ключ чужого пользователя;
- нет ли команды документа, которая сломается внутри транзакции executor (вложенная строгая изоляция, собственные транзакции, длинные операции, `statement_timeout`);
- верна ли семантика сохранения ошибок, особенно 409 конфликта версии и 422 нехватки остатка;
- доказывают ли тесты критериев то, что заявлено.

Каждое возражение — с файлом и строкой. Факты, которые ты не можешь проверить запуском, помечай как гипотезу. Lead проверит их опытом.
