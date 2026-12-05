## Сделано

- **N3.** Оба DTO используют `[]filter.Item`. Обработчики разбирают тело целиком через `DecodeRequestPreserveNumbers` и применяют `binding`. Явная метка `contract:"nullable"` позволяет генератору сохранить `null` в обоих контрактах. Контракты перегенерированы.
- **N2.** В `Payment` Go и TypeScript SDK добавлены строковые `feeAmount` и `netAmount`.
- **L1.** В TypeScript SDK `eventKind` допускает три значения из OpenAPI: `native_value`, `contract_log` и `internal_value`.
- **N4.** Комментарий фронтенда теперь указывает на `contract.ReportMeta` из `internal/domain/reports/contract`. [report-meta.ts](/Users/alexandrbogatiuk/GolandProjects/metapus/frontend/types/report-meta.ts:4)

## Критерии приёмки

| # | Критерий | Тест или проверка | Ключевое утверждение | Результат |
|---|---|---|---|---|
| 1 · N4 | Реэкспорты удалены, источник `ReportMeta` указан верно | `go build ./...` и сверка исходников | Девять реэкспортов удалены. Комментарий ссылается на пакет, где объявлен `ReportMeta`. | Прошло |
| 2 | `ListContent` без `loading` | `npm run typecheck` и ревью diff | `loading` удалён из пропов и реализации. Скелетон управляется через `initialLoading`. | Прошло |
| 3 · N3 | Строгий POST-фильтр с сохранением точности | `handlers` · `TestFilterBodiesRejectUnknownItemKeys`; `jsoncodec` · `TestExactRequestBindingPreservesFilterNumbersAndStrictMoney`; `contracts` · `TestGenerationUsesHTTPFacadePresenceAndSpecialTypes`; `boundary-contracts.spec.ts` · тесты XLSX export и batch action by filter | Оба маршрута возвращают 400 до вызова сервиса при `scale` или пропущенном обязательном поле. Числовой литерал и строка количества доходят до сервиса точно. Оба маршрута и обе Zod-схемы принимают `null` и отсутствие `filter`. Zod сохраняет точную строку и отклоняет `scale`. | Прошло |
| 4 | Фронтенд и сохранённые варианты без `scale` | `exact-filters.spec.ts`, `report-contracts.spec.ts`; `variants` · `TestSavedVariantReadsFilterWithoutScale` | Фильтры денег и количества сохраняют точные строки. Чтение сохранённого варианта исключает `scale` из результата. | Прошло |
| 5 | Точные фильтры денег и количества | `postgres/filter` · `TestExactFiltersIgnoreClientStorageHints`; `reporting/compiler` · `TestReportsResolveExactFiltersFromDatasetMetadata` | SQL получает точные значения по серверным метаданным. Компилятор отчётов сохраняет точные суммы и отклоняет значения вне контракта. | Прошло |
| 6 | Восстанавливается только истёкшая аренда outbox | `postgres` · `TestWorkerReliabilityOutboxOwnershipAndIsolation` | Живая аренда сохраняет владельца. Истёкшая возвращается в `pending` с очищенными полями захвата. | Прошло на PostgreSQL |
| 7 | Активация использует координатор приложения | `crypto_worker` · `TestOptionalExecutionFacadesFailClosedWhenAbsent`, `TestIntegrationActivationFinalityPostsDocumentOnce`, `TestActivationCostRepairFencingPreservesFinancialOwner`, `TestActivationFinalizationLocksTargetBeforeWorkflowRow`, `TestNetworkFeeV2ActivationUsesDocumentOwner` | Отсутствие координатора, сервиса или менеджера комиссий даёт отказ до транзакции. Интеграции подтверждают однократное проведение для `succeeded` и `reverted`, защиту восстановления, порядок блокировок и единственного владельца комиссии. | Прошло, включая PostgreSQL |
| 8 | Платёж Merchant API соответствует OpenAPI | `cryptohandlers` · `TestMerchantPaymentResponseCarriesEventIndex`; `api/openapi` · `TestMerchantV1PaymentEventIdentity` | Маппер сохраняет `native_value` с индексом `0` и `contract_log` с индексом `7`. Ключи ответов совпадают со схемой. `eventIndex` обязателен и имеет тип `integer/int64`, `logIndex` удалён. | Прошло |
| 9 · N2, L1 | SDK читают идентичность и суммы платежа | Go · `TestInvoiceDecodesPaymentEventIdentityAndAmounts`; TS · `test/payment.types.ts` через `npm test` | Go читает разные ненулевые комиссии и чистые суммы, включая строку `9007199254740993`. TS читает оба поля как строки из `invoice.payments`, принимает три вида событий и отклоняет `"unknown"` и обращение к `logIndex`. | Прошло |
| 10 | Контракты фронтенда актуальны | `go run ./cmd/http-contracts -check` | Сгенерированные типы, схемы и маршруты соответствуют Go-контрактам всех четырёх конфигураций. | Прошло |
| 11 | Комментарии `GetTenantID` описывают источник ID | Сверка исходников | Оба комментария указывают на контекст `WithTenant` и пустую строку при отсутствии тенанта. | Проверено ревью |

## Проверки

- `go build ./...`, `go vet ./...`, `go vet -tags integration ./...`, архитектурные и целевые Go unit-тесты — прошли.
- `golangci-lint run ./...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` и `make check-configurations` — прошли для `none`, `crypto`, `trade` и `automotive`.
- `(cd sdk/go && go test ./...)` и `(cd sdk/typescript && npm test)` — прошли.
- Фронтенд `npm run typecheck` — прошёл. `npm run test:unit` — **230 тестов прошли**. `npm run lint` — 0 ошибок, одно существующее предупреждение о зависимости `basisSource`. [auto-form.tsx](/Users/alexandrbogatiuk/GolandProjects/metapus/frontend/components/shared/auto-form.tsx:483)
- Обе группы из файла `integration` запущены штатным раннером с `METAPUS_TEST_ADMIN_DSN` на `localhost:55432` и `-race`. Прошли **19 тестов верхнего уровня**, без падений и пропусков.

## Изменённые файлы

18 файлов в этом цикле:

- `internal/infrastructure/http/` — `contracts/{generator,generator_test}.go`, `v1/dto/{export,document_operations}.go`, `v1/handlers/{list_export,document,filter_bodies_test}.go`.
- `frontend/` — `tests/unit/boundary-contracts.spec.ts`, `types/report-meta.ts`.
- Сгенерированные файлы фронтенда — `lib/generated/{http-contract-routes,http-contract-schemas}.ts`, `types/generated/http-contracts.ts`, `configuration/{crypto,trade}/lib/generated/http-contract-routes.ts`.
- `sdk/go/metapus/` — `types.go`, `client_test.go`.
- `sdk/typescript/` — `src/index.ts`, `test/payment.types.ts`.

## Отступления

Нет. Для N4 и п. 11 проверка комментариев выполнена сверкой исходников. Пункты 1 и 2 также подтверждены сборкой и проверкой типов соответственно.

## Вопросы к архитекторам

Нет.