## Сделано

- Реализован срез 008. Удалены девять реэкспортов отчётов, проп `ListContent.loading` и поле `filter.Item.Scale`. POST-обработчики выгрузки XLSX и массового действия строго разбирают вложенные фильтры и сохраняют точность чисел.
- `RecoverStuck(ctx)` использует срок сохранённой аренды. Воркер активации вызывает `outboundapp.NetworkOperationCoordinator` напрямую.
- Merchant API публикует `eventIndex` вместо `logIndex`. Обновлены OpenAPI до `2026-12-05`, Go и TypeScript SDK, фронтенд-контракты и документация. TypeScript SDK поднят до `0.2.0`. Комментарии `GetTenantID` уточнены.

## Критерии приёмки

| # | Критерий | Тест или проверка | Ключевое утверждение | Результат |
|---|---|---|---|---|
| 1 | Удалены реэкспорты отчётов | `go build ./...` и ревью diff | Все девять объявлений удалены из `internal/platform`, сборка проходит. | Прошло |
| 2 | `ListContent` без `loading` | `frontend` · `npm run typecheck` и ревью diff | `loading` удалён из пропов и реализации. Скелетон управляется через `initialLoading`. | Прошло |
| 3 | Строгий POST-фильтр с сохранением точности | `handlers` · `TestFilterBodiesRejectUnknownItemKeys`; `jsoncodec` · `TestExactRequestBindingPreservesFilterNumbersAndStrictMoney` | На обоих маршрутах `scale: 10000` даёт HTTP 400 до вызова сервиса. Без него соответствующий сервис получает `json.Number("922337203685477.5807")`. Тест декодера отдельно проверяет отказ на `scale`. | Прошло |
| 4 | Фронтенд и сохранённые варианты без `scale` | `frontend/tests/unit/{exact-filters,report-contracts}.spec.ts`; `variants` · `TestSavedVariantReadsFilterWithoutScale` | Фильтры денег и количества сохраняют точные строки и не содержат `scale`. Zod и серверный декодер читают сохранённый вариант с этим ключом и возвращают точное значение без него. | Прошло |
| 5 | Точные фильтры денег и количества | `postgres/filter` · `TestExactFiltersIgnoreClientStorageHints`; `reporting/compiler` · `TestReportsResolveExactFiltersFromDatasetMetadata` | SQL получает точные значения денег и количества, включая границы `int64`, по серверным метаданным. Компилятор отчётов сохраняет точные суммы и отклоняет недопустимый ввод. | Прошло |
| 6 | Восстанавливается только истёкшая аренда outbox | `postgres` · `TestWorkerReliabilityOutboxOwnershipAndIsolation` | Живая аренда остаётся в `processing` с прежним токеном. Истёкшая переходит в `pending` с очищенными полями захвата. Новый владелец получает новый токен. | Прошло на PostgreSQL |
| 7 | Активация использует координатор приложения | `crypto_worker` · `TestOptionalExecutionFacadesFailClosedWhenAbsent`, `TestIntegrationActivationFinalityPostsDocumentOnce`, `TestActivationCostRepairFencingPreservesFinancialOwner`, `TestActivationFinalizationLocksTargetBeforeWorkflowRow`, `TestNetworkFeeV2ActivationUsesDocumentOwner` | Nil-координатор отклоняет начало и финализацию. Через фабрику отсутствие сервиса блокирует обычную и восстановительную привязку, отсутствие менеджера комиссий блокирует обе финализации. Во всех четырёх случаях транзакция не открывается. Интеграции подтверждают однократное проведение для `succeeded` и `reverted`, защиту восстановления, порядок блокировок и единственного владельца комиссии. | Прошло, включая PostgreSQL |
| 8 | Платёж Merchant API соответствует OpenAPI | `cryptohandlers` · `TestMerchantPaymentResponseCarriesEventIndex`; `api/openapi` · `TestMerchantV1PaymentEventIdentity` | Маппер сохраняет `native_value` с индексом `0` и `contract_log` с индексом `7`. Ключи JSON совпадают с обязательными и полными наборами схемы в соответствующих случаях. `eventKind` и `eventIndex` обязательны, индекс имеет формат `integer/int64`, `logIndex` отсутствует в JSON и схеме. | Прошло |
| 9 | Merchant SDK читают идентичность события | `sdk/go/metapus` · `TestInvoiceDecodesPaymentEventIdentity`; `sdk/typescript` · `test/payment.types.ts` | Go заполняет `EventKind` и `EventIndex` из JSON. Компилятор TypeScript проверяет типы обоих полей и отклоняет обращение к `payment.logIndex`. | Прошло |
| 10 | Контракты фронтенда актуальны | `go run ./cmd/http-contracts -check` | Сгенерированные типы, схемы и маршруты соответствуют Go-контрактам всех четырёх конфигураций. | Прошло |
| 11 | Комментарии `GetTenantID` описывают источник ID | Ревью `internal/core/tenant/context.go` и `pkg/sdk/tenant/tenant.go` | Оба комментария указывают на тенант из `WithTenant` и пустую строку при его отсутствии. | Проверено ревью |

## Проверки

- `go build ./...`, `go vet ./...`, `go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/...` и Go unit-тесты пакетов из файла `unit` задачи, включая тест чтения сохранённого варианта — прошли.
- `golangci-lint run ./...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` и `make check-configurations` — прошли для `none`, `crypto`, `trade` и `automotive`.
- `(cd sdk/go && go test ./...)` — прошло. `(cd sdk/typescript && npm test)` — прошла проверка типов и 5 тестов. Для запуска восстановлено право исполнения локального `tsc` в `node_modules`.
- Фронтенд `npm run typecheck` — прошёл. `npm run test:unit` — **228 тестов прошли**. `npm run lint` — 0 ошибок, одно существующее предупреждение о зависимости `basisSource`. [auto-form.tsx](/Users/alexandrbogatiuk/GolandProjects/metapus/frontend/components/shared/auto-form.tsx:483)
- Обе группы из `integration` — **19 тестов прошли без пропусков** на свежей базе в кластере `localhost:55432` с указанным `METAPUS_TEST_ADMIN_DSN`. Временный Go overlay ограничил штатный раннер двумя группами задачи, логи записаны вне `.agents/`.
- Контрольная подстановка прежнего декодера и передача typed nil через фабрику вызвали ожидаемые падения целевых тестов. На рабочем коде оба теста прошли повторно.

## Изменённые файлы

51 файл, по каталогам:

- `api/openapi/` — `merchant-v1.yaml`, `merchant_v1_test.go`.
- `internal/platform/` — удалён `report_contract.go`.
- `internal/` — `bootstrap/worker/worker.go`, `core/tenant/context.go`, `domain/filter/types.go`, `domain/reports/variants/model_test.go`.
- `internal/infrastructure/` — `http/jsoncodec/exact_filters_test.go`, `http/v1/handlers/{document,filter_bodies_test,list_export}.go`, `reporting/compiler/exact_filters_test.go`, `storage/postgres/{filter/builder_test,outbox,worker_reliability_integration_test}.go`.
- `internal/configuration/crypto/infrastructure/crypto_worker/` — `account_activation.go`, `processor.go`, `crypto_network_operation_coordinator.go`, `optional_execution_ports_test.go`, `activation_cost_claim_integration_test.go`, `crypto_network_operation_coordinator_integration_test.go`, `network_fee_recognition_integration_test.go`, `selector_lock_order_integration_test.go`.
- `internal/configuration/crypto/infrastructure/http/cryptohttp/` — `cryptodto/merchant_public_api.go`, `cryptohandlers/{merchant_invoice,merchant_invoice_test}.go`.
- `frontend/` — `components/shared/list-content.tsx`, `lib/filter-utils.ts`, `lib/schemas/report-variants.ts`, `types/common.ts`, `tests/unit/{exact-filters,report-contracts}.spec.ts`.
- Сгенерированные файлы платформы — `frontend/lib/generated/{http-contract-routes,http-contract-schemas}.ts`, `frontend/types/generated/http-contracts.ts`.
- `frontend/configuration/crypto/` — `types/merchant-api.ts`, `types/generated/http-contracts.ts`, `lib/generated/http-contract-schemas.ts`.
- SDK — `pkg/sdk/tenant/tenant.go`, `sdk/go/metapus/{client_test,types}.go`, `sdk/typescript/{package.json,package-lock.json,src/index.ts,test/payment.types.ts}`.
- `docs/` — `crypto/crypto-processing-architecture.md`, `operations/{merchant-webhooks-production-readiness,tron-block-ingestion}.md`, `reference/merchant-public-api.md`, `sdk/CHANGELOG.md`, `systems/filtering.md`.

## Отступления

Нет. Для пунктов 1, 2 и 11 применено предусмотренное спецификацией ревью diff. Для пунктов 1 и 2 дополнительно прошли сборка и проверка типов соответственно.

## Вопросы к архитекторам

Нет.