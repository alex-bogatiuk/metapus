## Сделано

- Перенёс крипто-конфигурацию в `configurations/crypto`. Обновил импорты в Go-командах, пути к фикстурам и путь к `payment.html` в Playwright.
- Добавил `TestEveryConfigurationIsClassified`. Архитектурные проверки используют `repositoryConfigurations` и обнаруживают пустые каталоги, пропущенные пакеты в графе и отсутствующие адаптеры.
- Обновил `README.md`, `docs/`, шаблон scaffold и комментарии к SDK. В документации закрепил `configurations/` как общий каталог базовых конфигураций и надстроек.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | Ручная проверка `git ls-files`, `test ! -e`, `git diff --cached -M35%` | Старого каталога нет. Все 1 125 файлов распознаны как переименования, без отдельных добавлений и удалений. |
| 2 | Ручная проверка `git grep` | Выполнено частично. За пределами исторических записей старый путь остался в пяти файлах скиллов и в `cyber-baseline.md`. |
| 3 | `./internal/architecture` · `TestEveryConfigurationIsClassified`, `TestSDKConfigurationsUseOnlyThePublicAPI`, `TestConfigurationsDoNotDependOnEachOther`, `TestInternalLayerDependenciesPointInward`, `TestInnerPackagesDoNotTransitivelyDependOnAdapters`, `TestCryptoWorkerRuntimeDoesNotExecuteSQL`, `TestPostgresAdaptersDoNotDependOnCryptoWorker` | Проверены путь каждой записи, точные множества подкаталогов `configurations/` и `internal/configuration/`, обходы всех конфигураций, наличие пакетов существующих слоёв в графе и обход `outbound_repo`. На временной копии подтверждены ожидаемые падения при неверном пути, лишних каталогах и пустых обходах. |
| 3 | `./configurations/crypto/infrastructure/crypto_worker` · `TestGenericOrchestrationDoesNotImportFamilyAdapters` | Проверены импорты рабочих файлов и существование каталогов запрещённых адаптеров. Пустой список файлов и отсутствующий каталог адаптера вызывают падение. |
| 4 | `content` · `TestHTTPArtifactsStayCurrent`, `TestRegistryCoversOwnedJSONDTOs`, `TestRegisterRefColumnsNameRegisteredEntities` | Сгенерированные артефакты сверены с файлами репозитория. Тесты нашли платформенные DTO и объявления регистров по пересчитанным путям. |
| 4 | `cryptohandlers` · `TestMerchantPaymentResponseCarriesEventIndex`; `cryptohttp` · `TestRegisterPaymentPageServesThemeableCheckout`; `domain/crypto` · `TestPublicEventCatalogMatchesOpenAPIAndAllSDKs`, `TestInvoiceCompletedGoldenWebhookFixture`; `cryptointegrations` · `TestMigrationProviderChecksMatchTheCatalog`; `crypto_document_repo` · `TestExpirationOrchestratorLocksInvoiceBeforeWallet` | OpenAPI, встроенный HTML, фикстуры событий, SQL миграции и исходник оркестратора доступны. Все девять тестов критерия прошли без пропусков. |
| 5 | `go test -short ./...`; все три строки `integration`; `crypto_repo` · `TestWorkerDatabaseRoleDeniesWhatTheWorkerMustNotTouch`; `migration` · `TestRunAllFreshCryptoLifecycleSchema` | Короткие и интеграционные прогоны зелёные, включая `crypto_worker` и `cmd/public-test-bootstrap`. Скрипт роли найден, разрешённые и запрещённые операции проверены на PostgreSQL. Миграция чистой схемы прошла. Обнаружены все 19 обязательных тестов. |
| 6 | `go run ./cmd/http-contracts -check`, `make check-configurations`, `tests/public-checkout.spec.ts` | HTTP-контракты совпали со сгенерированными файлами. Все четыре конфигурации собраны. Playwright прочитал HTML по новому пути и прошёл 23 сценария. |
| 7 | Ручная проверка Markdown-ссылок и раскладки | Все 129 проверенных ссылок в изменённых документах разрешаются. Раскладка в `README.md` и `docs/` актуализирована. Правки скиллов подготовлены отдельным патчем. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошла.
- `go test -short ./...` и целевые тесты путей с `-v` — прошли.
- `golangci-lint run ./configurations/crypto/... ./cmd/... ./internal/architecture/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` и `make check-configurations` — прошли.
- `go test -tags=integration -list '^Test' ./...` — 19 из 19 обязательных тестов найдены.
- `go run ./cmd/integration-test -v` по трём строкам `integration` — все три прогона прошли. Пропущен только `TestTRC20SweepReserveLiveAcceptance`, как допускает спецификация.
- Playwright `tests/public-checkout.spec.ts` — 23 из 23 в Docker после отказа запуска Chromium на macOS.

## Отступления

- Основной индекс Git доступен только для чтения. `git mv` и проверка переименований выполнены через временный индекс.
- `.agents/skills/` доступен только для чтения. Подготовил [патч для пяти файлов скиллов](/tmp/metapus-sol014-skills.patch), `git apply --check` прошёл. В `.agents/consensus/cyber-baseline.md` сохранил старую ссылку согласно вашему ограничению на правки `.agents/consensus/`.
- Для критериев №1, №2 и №7 спецификация задаёт ручные проверки Git и Markdown-ссылок. Отдельных Go-тестов для них нет.

## Вопросы к архитекторам

- Нет.