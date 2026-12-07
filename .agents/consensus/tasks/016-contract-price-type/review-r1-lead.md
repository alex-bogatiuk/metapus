# 016 — ревью Lead, цикл 1 (до чтения Neon)

Прочитал целиком: `contract_trade/model.go`, `contract_trade_repo/repo.go`, `pkg/sdk/catalogs/contract`, `pkg/sdk/sdktest/router.go`, правки `catalog_repo/extension.go`, `document_repo/extension.go`, `register.go` (порядок хуков заказа), `customer_order/state.go` (`ApplyContractPriceType`), `price_type_repo.Referenced`, миграцию `00001`, CHANGELOG. Тесты: `TestTwoExtensionsOfOnePlatformCatalog`, `TestContractPriceType*` (структура и ключевые проверки).

## Матрица критериев

| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestTwoExtensionsOfOnePlatformCatalog` | да для справочника: обе таблицы, фильтр и поиск каждого расширения. Путь документа (`document_repo.ExtendedRepository.RegisterExtensionTable`) не покрыт — см. L2 |
| 2 | `TestBeforeWrite/*`, `TestValidate` | да |
| 3 | `TestApplyContractPriceType/*` | да |
| 4–9 | `TestContractPriceType*` | да; К7 — с реестром из `NewRouter` через новую фикстуру |
| 10–11 | gates, `route-extensions.spec.ts` | зелёные |

## Замечания

| # | Тяжесть | Место | Замечание |
|---|---|---|---|
| L1 | minor | `pkg/sdk/sdktest/router.go` | Новый публичный символ SDK `sdktest.NewRouter` (тег `integration`) не записан в `docs/sdk/CHANGELOG.md` 5.2.0 и в перечень `sdktest` в CHANGELOG/README. Сам он допустим: тонкая обёртка для тестов, в `pkg/sdk/http/v1` есть `RouterConfig`, но нет `NewRouter`, а без него конфигурация не получит метаданные расширений публичным путём |
| L2 | minor | `internal/infrastructure/storage/postgres/document_repo/extension.go:57` | Два расширения шапки документа не проверены тестом (строки без покрытия). Код симметричен справочнику и тривиален |
| L3 | nit | `configurations/trade/domain/catalogs/contract_trade/model.go`, `contract_trade_repo/repo.go`, `pkg/sdk/catalogs/contract/contract.go` | Нет doc-комментариев у экспортируемых `CodePriceTypeForSupply`, `ContractTrade`, `Validate`, `Reader` репозитория и алиасов SDK. Повтор L2 из 015 |
| L4 | nit | `contract_trade/model.go:21` | Текст 400 «Укажите вид цен продажи» вместо согласованного «Выберите вид цен или оставьте поле пустым»: поле необязательное, а текст звучит как требование заполнить |

Блокеров и major нет.
