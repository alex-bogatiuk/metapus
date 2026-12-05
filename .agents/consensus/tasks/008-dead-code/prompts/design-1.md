# Задача 008, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/008-dead-code/spec.md`. Задача убирает мелкий мёртвый код и следы совместимости: реэкспорты отчётов, алиас `loading`, `Scale` у элемента фильтра, игнорируемый `timeout` у `RecoverStuck`, фасад `CryptoNetworkOperationCoordinator`, переименование `logIndex → eventIndex` в Merchant API и ложный комментарий у `tenant.GetTenantID`.

Контекст. Стадия MVP: клиентов и стенда нет. Слои совместимости запрещены: `.agents/rules/GLOBAL.md` §0, `docs/reference/development-rules.md` §0. Версии и CHANGELOG поднимаются. Форматы внешних систем — их контракт.

Прочитай:
- `internal/platform/report_contract.go`, `internal/platform/` целиком;
- `frontend/components/shared/list-content.tsx`, `catalog-list-page.tsx`;
- `internal/domain/filter/types.go`, `pkg/sdk/filter/filter.go`, `frontend/types/common.ts`, `frontend/lib/filter-utils.ts`, `internal/infrastructure/http/jsoncodec/`, `internal/infrastructure/http/v1/handlers/base.go:147`, `internal/domain/reports/variants/model.go`, `internal/infrastructure/reporting/compiler/`, `docs/systems/filtering.md`;
- `internal/infrastructure/storage/postgres/outbox.go` (`RecoverStuck`), `internal/bootstrap/worker/worker.go:393`;
- `internal/configuration/crypto/infrastructure/crypto_worker/crypto_network_operation_coordinator.go`, `account_activation.go`, `processor.go:580`, `optional_execution_ports_test.go`, `internal/configuration/crypto/application/outboundapp/activation_finality.go`;
- `internal/configuration/crypto/infrastructure/http/cryptohttp/cryptodto/merchant_public_api.go`, `cryptohandlers/merchant_invoice.go:531`, `sdk/go/metapus/types.go`, `sdk/typescript/src/index.ts`, `sdk/python/`, `frontend/configuration/crypto/types/merchant-api.ts`, `docs/reference/merchant-public-api.md`, вебхуки мерчанта (полезная нагрузка платежа);
- `internal/core/tenant/context.go`, `pkg/sdk/tenant/tenant.go`.

Оцени:
1. Полноту. Нет ли других пользователей удаляемого: `scale` в сохранённых вариантах отчётов и автоматизациях, `logIndex` в полезной нагрузке вебхуков или в Python SDK, `DefaultStuckTimeout` вне репозитория платформы.
2. Решение `logIndex → eventIndex` вместо удаления. Нужно ли поднимать версию конфигурации крипто или версию Merchant API.
3. Удаление `Scale`: строгий разбор тела против нестрогого `?filter=`. Верно ли оставлено в «Что не входит».
4. Решение оставить `tenant.GetTenantID` и не сводить его с `appctx.GetTenantID`.
5. Критерии приёмки: докажут ли тесты утверждения и не пропущены ли состояния.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, …
