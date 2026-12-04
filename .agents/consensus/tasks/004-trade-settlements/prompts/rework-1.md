# Задача 004, доработка после ревью цикла 1

Спецификация прежняя: `.agents/consensus/tasks/004-trade-settlements/spec.md`. Сводное ревью: `.agents/consensus/tasks/004-trade-settlements/review-r1.md`, полный текст замечаний Neon: `.agents/consensus/tasks/004-trade-settlements/neon-review-1.json`. Исправь каждое замечание ниже и добавь тест, который падает без исправления, где это сказано. Остальное не трогай.

## Обязательно

**N1 (blocker) — граница `pkg/sdk`.** `pkg/sdk` — только алиасы и тонкие обёртки с тем же именем, что у внутреннего символа (правило — `docs/sdk/README.md`, `TestSDKIsAFacade`). Сейчас `sdktest.Assemble`, `sdktest.WithSecurityProfile`, `sdktest.MovementRefResolver` и пакет `sdktest/postingtest` нарушают его.
- Удали `pkg/sdk/sdktest/configuration_integration.go` и `pkg/sdk/sdktest/postingtest/`.
- Вместо них — одноимённые обёртки и алиасы в пакетах SDK, которые уже фасадят нужный внутренний пакет:
  - `pkg/sdk/registers/accumulation`: алиас `Visitor` на внутренний `accumulation.Visitor`; доменные тесты вызывают `(accumulation.Visitor{}).CollectMovements(ctx, doc, set)` сами;
  - `pkg/sdk/configuration`: `Assemble`;
  - `pkg/sdk/postgres`: `NewRefResolverRepo`;
  - для профиля доступа в тестах — алиас `SecurityProfile` и обёртка `BuildSecurityContext` в `pkg/sdk/security_profile`, `WithDataScope` в `pkg/sdk/security` (проверь, каких из них ещё нет). Склейку «профиль → контекст» держи в тестовом хелпере самой конфигурации; админ определяется как `user := appctx.GetUser(ctx); user != nil && user.IsAdmin` — без паники при отсутствии пользователя.
- Запись в `docs/sdk/CHANGELOG.md` (новая версия `3.14.0`, только добавления) и, где нужно, в `docs/sdk/README.md`. `sdk.APIVersion` → `3.14.0`. `trade.APIVersion()` и `automotive.APIVersion()` → `3.14.0` с комментарием, зачем. Строку spec «`pkg/sdk` не меняется» в отчёте отметь как отступление.

**N2 (major) — `TestSDKTestStaysInTests` ловит подпакеты.** `internal/architecture/sdk_boundary_test.go:142`: совпадение `value == sdkTestPkg || strings.HasPrefix(value, sdkTestPkg+"/")`. Проверь, что тест падает, если рабочий (не `_test.go`, не `*test`) файл конфигурации импортирует подпакет `sdktest/...` — опытом, без коммита такого файла; команду и вывод — в отчёт.

**N3 (major) — открытая точка расширения вместо закрытого `switch`.** В `configurations/trade/domain/settlement_parties` объяви публичный интерфейс документа с расчётными реквизитами: `SettlementParties() Parties` и доступ к организации для подстановки по умолчанию (например, `SetOrganizationID(id.ID)` — выбери одно и опиши в комментарии). Реализуй его на `CustomerOrder`, `GoodsIssue`, `GoodsReceipt`.
- Удали `settlementFieldsOf` и `switch` по типам из `configurations/trade/content/settlement_parties.go`.
- `settlementPosting.InstallPosting` проверяет любой документ, реализующий интерфейс (`if d, ok := doc.(settlement_parties.Document); ok`), — значит, и документы надстроек.
- `configureSettlementHooks` получает ограничение типа на интерфейс, так что nil-паники больше нет на уровне компиляции.
- Тест: документ, который не из трёх известных типов, но реализует интерфейс, проходит через `settlementPosting` и получает отказ с кодом `trade` при неверном договоре (модульный тест с фейковым `Reader` или интеграционный — на твой выбор, но он должен падать при возврате к `switch`).

## Также исправить

- **N4.** В `BeforeCreate` — `ValidateReferences` для плательщика и договора (нулевые UUID) до любого обращения к БД; если `DefaultOrganization` уже нашла и заблокировала организацию, не вызывай повторно `HasActiveOrganization`, проверяй только договор. `Repo.GetByID` для обхода `PostAndSave` сохрани. Тест: создание с `organizationId` пропущенным и нулевым `contractId` даёт 400 без запросов к БД (фейковый `Reader`, который падает при вызове).
- **N5.** `GoodsIssue.RegisterMovements` и `GoodsReceipt.RegisterMovements`: при `OrganizationID == nil` или нулевом — ошибка валидации (`apperror.NewValidation`), не паника. Модульный тест на оба документа.
- **N6.** В `TestSeedMakesADefaultOrganization` — случай: активная `Z` (больший код) уже основная, `B` (меньший код) — нет; `Seed(Demo: true)` оставляет `Z` единственной основной, `B` не трогает.
- **L2.** `OrganizationDimensions` при отсутствии организации возвращает пустую карту, как в spec.

В отчёте — таблица «замечание → изменение → тест» и результаты тех же проверок, что в первом отчёте (включая `go test -short ./internal/architecture/...`, `go vet -tags integration ./...`, `go run ./cmd/http-contracts -check`, `make check-configurations` и интеграционные тесты `trade` и `automotive`).
