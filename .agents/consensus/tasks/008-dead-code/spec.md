# 008 — Мелкий мёртвый код и следы совместимости

> План: анализ устаревшего кода перед первым production-релизом, группа 3 · Статус: agreed

## Зачем
Стадия MVP (`.agents/rules/GLOBAL.md` §0): слоёв совместимости нет, старое удаляется в том же изменении. В коде остались мелкие следы прежних форм: реэкспорты без пользователей, алиасы пропов, поле фильтра, которое сервер не читает, игнорируемый параметр, фасад-обёртка и поле публичного API, названное по старому смыслу. Каждый из них вводит читателя в заблуждение: кажется, что значение на что-то влияет или что старый путь кому-то нужен. Потребитель — разработчики платформы и конфигураций, интеграторы Merchant API.

## Что входит
1. **Реэкспорты отчётов.** Удалить `internal/platform/report_contract.go`: девять алиасов типов `contract.*`, у которых нет ни одного пользователя (`git grep 'platform\.Report…'` пуст).
2. **Алиас `loading` у `ListContent`.** Удалить проп `loading` из `frontend/components/shared/list-content.tsx` («Legacy alias»). Единственный вызов (`catalog-list-page.tsx:660`) уже передаёт `initialLoading`.
3. **`Scale` в фильтрах списков.**
   - Удалить поле `Scale` из `internal/domain/filter.Item` («Legacy display hint; never trusted for conversion»).
   - Удалить `scale` из `AdvancedFilterItem` (`frontend/types/common.ts`) и `scaleOpt` из `buildFilterItems` (`frontend/lib/filter-utils.ts`).
   - Вложенный `filter` в телах POST разбирается строго: неизвестный ключ элемента даёт 400 до обращения к сервису, числовые литералы сохраняются (N1). Это касается выгрузки XLSX (`handlers/list_export.go:53`) и массового действия по фильтру (`handlers/document.go:843`). Сейчас оба места вызывают нестрогий `json.UnmarshalPreserveNumbers`. Вариант решения — общий разбор через `jsoncodec.DecodeRequestPreserveNumbers` над `bytes.Reader`. Фронтенд прекращает отправку `scale` в том же срезе.
   - Удалить `scale` и из ручной Zod-схемы `advancedFilterItemSchema` (`frontend/lib/schemas/report-variants.ts:15`) (N4).
   - Тесты, которые подставляли `Scale: math.MaxInt` как доказательство, что поле не влияет, переписать без поля. Фильтры по количеству и деньгам должны остаться точными.
   - `valueScale` в метаданных полей и `Scale` в схеме отчётов (`reports/schema.Field`) — другие поля с действующим смыслом. Их не трогать.
4. **Игнорируемый `timeout` у `OutboxRelay.RecoverStuck`.**
   - Сигнатура становится `RecoverStuck(ctx)`: срок определяет сохранённая аренда (`lease_until`), параметр давно игнорируется (`_ = timeout // Compatibility`).
   - Удалить `_defaultStuckTimeout` и `DefaultStuckTimeout()` с устаревшими комментариями.
   - Поправить вызовы в `internal/bootstrap/worker/worker.go` и тестах.
5. **Фасад `CryptoNetworkOperationCoordinator`.**
   - Удалить тип-обёртку из `crypto_worker/crypto_network_operation_coordinator.go` («Compatibility facade»). Он только встраивает `*outboundapp.NetworkOperationCoordinator` и повторяет его четыре метода с проверкой nil, а методы приложения сами безопасны для nil-получателя (`activation_finality.go:63`, `:126`).
   - `AccountActivationExecutor` и тесты получают `*outboundapp.NetworkOperationCoordinator`.
   - Сборку координатора оставить функцией в `crypto_worker` (новое имя — на усмотрение исполнителя). Она по-прежнему превращает nil `*Service` и nil `*FeeBudgetManager` в nil-интерфейсы, без ловушки typed-nil. Это доказывается тестом через саму фабрику (N5).
6. **`logIndex` в Merchant API.**
   - Поле `MerchantPaymentResponse.LogIndex` (`json:"logIndex"`) «retained for compatibility» хранит `EventIndex`. Это индекс события внутри вида `eventKind` (лог EVM, контракт TRON, callValueInfo), а не только лог.
   - Переименовать в `eventIndex` (`EventIndex`) в DTO, маппинге `merchant_invoice.go`, OpenAPI `api/openapi/merchant-v1.yaml` (`Payment.required` и `Payment.properties`, тип `integer/int64`, описание без «retained for compatibility»), Go SDK (`sdk/go/metapus/types.go`), TypeScript SDK (`sdk/typescript/src/index.ts`), во фронтенд-типах крипто (`frontend/configuration/crypto/types/merchant-api.ts`) и в сгенерированных контрактах (N2). Python `get_invoice` возвращает словарь — менять нечего.
   - Добавить `eventKind` в `Payment` Go и TS SDK (N3): без него индекс неоднозначен.
   - Поднять датированную `info.version` в `merchant-v1.yaml` (N2). `configuration.Versioned` и `APIVersion()` крипто не трогать: они о совместимости слоёв и версии платформенного SDK, а не о формате HTTP. `MerchantWebhookAPIVersion` не трогать: конверт вебхука не меняется, а платёжный вебхук уже передаёт `eventIndex` и `paymentId`.
   - Обновить документацию: `docs/reference/merchant-public-api.md`, `docs/operations/tron-block-ingestion.md:34`, `docs/operations/merchant-webhooks-production-readiness.md:86` (там evidence EVM — `transactionHash + logIndex` лога; уточнить, что в API это `eventIndex`).
   - Поднять версию TypeScript SDK (`0.1.0 → 0.2.0`). Записать изменение в историю изменений Merchant API, если она есть; если её нет — в раздел совместимости `merchant-public-api.md`.
   - В документации различить три идентичности (N3): платёж (`id`), событие сети (сеть + `txHash` + `eventKind` + `eventIndex`) и доставку вебхука (`Metapus-Event-Id`).
7. **Комментарий «Alias for backwards compatibility» у `tenant.GetTenantID`.** Функция не алиас, а удобный доступ к ID тенанта запроса: 42 вызова в платформе и крипто, есть в `pkg/sdk/tenant`. Её оставить. Ложный комментарий исправить в `internal/core/tenant/context.go` и `pkg/sdk/tenant/tenant.go`: функция возвращает ID тенанта, привязанного к контексту через `WithTenant` (HTTP-запрос или воркер), либо пустую строку (N7).

## Что не входит
- Строгий разбор `?filter=` в списках (`handlers/base.go:150`: `UnmarshalPreserveNumbers` без запрета неизвестных полей). Это отдельное решение о строгости query-фильтров. После среза лишний ключ в элементе query-фильтра молча игнорируется, остальные условия применяются, как раньше.
- Автоматизации: прямого потребителя `Item.Scale` в них нет. Пропуск выбранного варианта отчёта при фоновом формировании (`bootstrap/worker/worker.go:478` передаёт `nil` вместо загрузчика вариантов, `VariantSnapshot` без `AdvancedFilters`) может расширить выборку. Это отдельная задача, не связанная с удалением поля (N4).
- Два источника ID тенанта: `appctx.GetTenantID` (из пользователя) и `tenant.GetTenantID` (из запроса). У них разный смысл, сведение их — отдельный разбор.
- Группы 4–6 анализа: legacy-ветки фронтенда, долги архитектурных тестов, решения владельца.

## Решения
- Всё — удаление или переименование в той же форме. Новых механизмов нет. Правило §0: без алиасов, без `Deprecated`, без игнорируемых параметров.
- `filter.Item` публичен через `pkg/sdk/filter` (алиас), поэтому удаление поля — изменение SDK. Запись в `docs/sdk/CHANGELOG.md` в разделе 4.0.0 «Удалено», как в задачах 005–007. `APIVersion` уже 4.0.0 и не меняется.
- `logIndex → eventIndex`: удалять поле без замены нельзя. Вместе с сетью, `txHash` и `eventKind` оно определяет событие сети, которым оплачен счёт. Повторы доставки вебхуков мерчант распознаёт по `Metapus-Event-Id`, а не по этому полю. Отвергнутая альтернатива — оставить оба имени: это слой совместимости.
- Фасад координатора: отвергнут вариант оставить тип ради имени в `account_activation.go`. Обёртка ничего не добавляет к типу приложения.

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции трёх историй, существующие данные | Не затрагивает: схема не меняется, колонка `event_index` остаётся. Сохранённые варианты отчётов (`AdvancedFilters []filter.Item`) с `scale` читаются нестрогим `json.Unmarshal` — проверить исполнителю; в сидах `scale` нет |
| HTTP API: тела запросов и ответов, контракты фронта | Вложенный `filter` с неизвестным ключом элемента в телах выгрузки и массового действия → 400. Ответ Merchant API: `logIndex` → `eventIndex`, OpenAPI `merchant-v1.yaml` с новой `info.version`. Перегенерировать `http-contracts` платформы и крипто |
| Формы и списки фронта | `ListContent` без `loading`; фильтры списков без `scale`. Отображение не меняется |
| Права: роли, FLS, RLS | Не затрагивает: проверки прав не связаны с удаляемыми полями |
| Фильтры, поиск в списке, `isNull`/`isNotNull` (`filtering.md`) | `filter.Item` без `Scale`; семантика хранения по-прежнему из регистрации поля (`FieldSpec`). Тесты точных фильтров денег и количества остаются зелёными |
| Поиск ссылок и связанные документы | Не затрагивает: не использует `filter.Item.Scale` |
| Удаление помеченных | Не затрагивает |
| Загрузка и выгрузка XLSX (`data-import.md`) | Выгрузка принимает `filter` как `[]filter.Item`: тело с `scale` отвергается, фронтенд его больше не шлёт |
| Проведение, регистры | Не затрагивает |
| Хуки, outbox, автоматизации, уведомления | `RecoverStuck(ctx)` — поведение то же (аренда), меняется только сигнатура |
| Отчёты и дерево полей (`reporting-system.md`) | Расширенные фильтры отчётов используют `filter.Item`: без `Scale`. `reports/schema.Field.Scale` остаётся |
| Печатные формы | Не затрагивает |
| Транзакции и конкурентная запись | Не затрагивает: координатор активации тот же объект приложения, транзакции те же |
| Многоарендность | Только комментарий `tenant.GetTenantID` |
| `pkg/sdk` | `filter.Item` без `Scale` (CHANGELOG 4.0.0 «Удалено»). Merchant SDK (Go, TS, Python) — `eventIndex` |

## Файлы
| Файл | Что |
|---|---|
| `internal/platform/report_contract.go` | удалить |
| `frontend/components/shared/list-content.tsx` | убрать `loading` |
| `internal/domain/filter/types.go` | убрать `Scale` |
| `frontend/types/common.ts`, `frontend/lib/filter-utils.ts`, `frontend/lib/schemas/report-variants.ts` | убрать `scale` |
| `internal/infrastructure/http/v1/handlers/{list_export,document}.go` | строгий разбор вложенного `filter` |
| `api/openapi/merchant-v1.yaml`, `api/openapi/merchant_v1_test.go` | `eventIndex`, `info.version`, проверка договора |
| `internal/infrastructure/reporting/compiler/exact_filters_test.go`, `internal/infrastructure/storage/postgres/filter/builder_test.go`, `internal/infrastructure/http/jsoncodec/exact_filters_test.go` | без `Scale`; `scale` в теле отвергается |
| `internal/infrastructure/storage/postgres/outbox.go`, `internal/bootstrap/worker/worker.go`, `worker_reliability_integration_test.go` | `RecoverStuck(ctx)` |
| `internal/configuration/crypto/infrastructure/crypto_worker/{crypto_network_operation_coordinator,account_activation,processor,optional_execution_ports_test,*_integration_test}.go` | без фасада |
| `internal/configuration/crypto/infrastructure/http/cryptohttp/{cryptodto/merchant_public_api,cryptohandlers/merchant_invoice}.go` | `eventIndex` |
| `sdk/go/metapus/types.go`, `sdk/typescript/src/index.ts`, `sdk/typescript/package.json`, тесты SDK | `eventKind`, `eventIndex`, версия TS SDK |
| `frontend/configuration/crypto/types/merchant-api.ts`, сгенерированные контракты | `eventIndex` |
| `internal/core/tenant/context.go`, `pkg/sdk/tenant/tenant.go` | комментарий |
| `docs/…` | см. «Документация» |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | Реэкспортов отчётов нет, сборка цела | `go build ./...` в gates; ревью diff | в `internal/platform` нет ни одного из девяти объявлений `report_contract.go` (N6) |
| 2 | `ListContent` не принимает `loading` | `npm run typecheck` в gates; ревью diff | `loading` удалён из `ListContentProps` и из реализации (N6) |
| 3 | Вложенный фильтр с `scale` в теле POST отвергается до сервиса; без него точное значение сохраняется | `./internal/infrastructure/http/v1/handlers` · `TestFilterBodiesRejectUnknownItemKeys` (новый; имя — на усмотрение исполнителя) | для выгрузки XLSX и массового действия по фильтру: тело с `"scale":10000` в элементе → 400, сервис не вызван; то же тело без `scale` и с `"value":922337203685477.5807` для количества доходит до сервиса с точной строкой. Плюс `jsoncodec` · `TestExactRequestBindingPreservesFilterNumbersAndStrictMoney` с `scale` в списке отвергнутых тел |
| 4 | Фронтенд не отправляет `scale`, точность фильтров сохранена, сохранённый вариант читается без `scale` | `frontend/tests/unit/exact-filters.spec.ts`; разбор варианта — существующий или новый unit-тест `report-variants` | `buildFilterItems` для количества (`valueScale: 10000`) и денег возвращает элементы без ключа `scale`; `variantConfigSchema` разбирает вариант с точной строкой значения и выдаёт `advancedFilters` без `scale` |
| 5 | Точные фильтры денег и количества работают без `Scale` | `./internal/infrastructure/storage/postgres/filter` · `TestExactFiltersIgnoreClientStorageHints`; `./internal/infrastructure/reporting/compiler` · `TestReportsResolveExactFiltersFromDatasetMetadata` | прежние утверждения о семантике хранения из `FieldSpec` выполняются без поля |
| 6 | `RecoverStuck(ctx)` возвращает в `pending` только сообщения с истёкшей арендой | `./internal/infrastructure/storage/postgres` · `TestWorkerReliabilityOutboxOwnershipAndIsolation` (интеграционный) | живая аренда не отбирается, истёкшая — отбирается; вызов без параметра |
| 7 | Активация работает с координатором приложения; отсутствие координатора или его зависимости — отказ | `./internal/configuration/crypto/infrastructure/crypto_worker` · `TestOptionalExecutionFacadesFailClosedWhenAbsent`; интеграционные тесты координатора | nil `*outboundapp.NetworkOperationCoordinator` даёт ошибку на `EnsureActivationBroadcast` и `FinalizeActivation`. Через фабрику `crypto_worker` (N5): без `Service` отказывают `EnsureActivationBroadcast` и `RecoverActivationBroadcast`, без `FeeBudgetManager` — `FinalizeActivation` и `FinalizeActivationRepair`. Остальные зависимости заданы; ошибка — «координатор не настроен», до открытия транзакции. Интеграционные сценарии без изменений утверждений |
| 8 | Merchant API отдаёт `eventKind` и `eventIndex`, не `logIndex`, и это совпадает с OpenAPI | `cryptohandlers` · `TestMerchantPaymentResponseCarriesEventIndex` (новый); `api/openapi` · тест договора `Payment` (новый или расширенный `merchant_v1_test.go`) | JSON маппера для двух платежей — индекс 0 и ненулевой, разные `eventKind` — содержит `eventKind` и `eventIndex` с значениями источника и не содержит `logIndex`. Схема `Payment` требует `eventKind` и `eventIndex` (`integer/int64`), `logIndex` нет ни в `required`, ни в `properties`. Ключи JSON маппера совпадают с `Payment.properties` (N2) |
| 9 | SDK мерчанта читают `eventKind` и `eventIndex` | `sdk/go/metapus` · `go test` (разбор примера); `sdk/typescript` · `npm test` с проверкой компилятором (N3) | Go: разбор JSON платежа заполняет `EventKind` и `EventIndex`. TS: файл, который проверяет `tsc`, обращается к `payment.eventKind` и `payment.eventIndex`, а `@ts-expect-error` на `payment.logIndex` подтверждает его отсутствие |
| 10 | Контракты фронта соответствуют API | `go run ./cmd/http-contracts -check` в gates | сгенерированные файлы платформы и крипто актуальны |
| 11 | Комментарий `GetTenantID` описывает источник ID | ревью | ID тенанта, привязанного через `WithTenant`, или пустая строка (N7) |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/...
go test -short ./internal/domain/filter/... ./internal/infrastructure/http/jsoncodec/... ./internal/infrastructure/storage/postgres/filter/... ./internal/infrastructure/reporting/compiler/... ./internal/configuration/crypto/infrastructure/crypto_worker/... ./internal/configuration/crypto/infrastructure/http/cryptohttp/...
golangci-lint run ./...
go run ./cmd/http-contracts -check
(cd sdk/go && go test ./...)   # отдельный модуль
(cd sdk/typescript && npm test)
```

Интеграционные — файл `integration` задачи.

## Документация
- `docs/sdk/CHANGELOG.md` 4.0.0 «Удалено»: поле `Scale` у `filter.Item`.
- `docs/reference/merchant-public-api.md`: `eventIndex` в примере и описании поля платежа (индекс события в пределах `eventKind`), запись о переименовании.
- `docs/operations/tron-block-ingestion.md:34`: без «сохраняет совместимость»; поле — `eventIndex`.
- `docs/operations/merchant-webhooks-production-readiness.md:86`: evidence EVM — `transactionHash` и индекс лога; в API — `eventIndex`.
- `docs/crypto/crypto-processing-architecture.md:801`: строка о файле координатора — по факту после среза.
- `docs/systems/filtering.md:58`: подсказкой отображения остаётся только `fieldType`; `scale` у элемента фильтра нет, тело с ним отвергается.
- README SDK (Go, TS, Python), если упоминают `logIndex`.
