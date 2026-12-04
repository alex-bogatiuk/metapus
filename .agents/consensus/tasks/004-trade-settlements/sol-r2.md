## Сделано

| Замечание | Изменение | Тест |
|---|---|---|
| N1 | Удалил временные хелперы из `sdktest`. Вынес одноимённые алиасы и обёртки в пакеты SDK, сборку профиля перенёс в тесты `trade`. Поднял версии SDK, `trade` и `automotive` до `3.14.0`. [CHANGELOG](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/sdk/CHANGELOG.md:5) | `TestSDKIsAFacade`, `TestCompatible`, `TestWithSecurityProfileWithoutUser`, тесты движений и стека |
| N2 | `TestSDKTestStaysInTests` проверяет `sdktest` и его подпакеты. | Временный рабочий файл с импортом подпакета вызвал отказ. Со старым точным сравнением тот же опыт прошёл. Временный файл удалён. |
| N3 | Ввёл `settlement_parties.Document`. `SetOrganizationID(id.ID)` присваивает основную организацию по значению. Хуки требуют интерфейс при компиляции, модуль проведения применяет его к любому документу. | `TestSettlementPostingChecksOtherDocumentTypes` получает 422 с `TRADE_INVALID_CONTRACT` для нового типа документа. При возврате закрытого `switch` тест падает. |
| N4 | `BeforeCreate` проверяет нулевые ссылки до `Repo.GetByID` и вызовов `Reader`. Поиск сохранённого черновика оставлен для `PostAndSave`. После выбора основной организации хук проверяет только договор. | `TestSettlementBeforeCreateRejectsZeroReferencesBeforeReading`, `TestSettlementBeforeCreateReadsTheDefaultOrganizationOnce` |
| N5 | Обе накладные возвращают ошибку валидации при сборе движений с отсутствующей или нулевой организацией. | `TestRegisterMovementsRequiresOrganization` в пакетах `goods_issue` и `goods_receipt` |
| N6 | Добавил сценарий с уже основной Z и меньшим кодом B. Сид сохраняет Z единственной основной, признак и версия B остаются прежними. | `TestSeedMakesADefaultOrganization/keeps_the_existing_default_with_a_higher_code` |
| L2 | `OrganizationDimensions` возвращает инициализированную пустую карту для `nil` и нулевого UUID. | `TestOrganizationDimensions` |

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./configurations/trade/content` · `TestGoodsIssueOwesThePayer` | Долг равен сумме строк и относится к покупателю или отдельному плательщику. Продажи относятся к покупателю. Проверены договор и нулевой UUID, две организации и две валюты. |
| 2 | `./configurations/trade/content` · `TestGoodsReceiptOwesTheSupplier` | Долг перед поставщиком равен сумме строк с договором и без него. Остатки двух организаций разделены. |
| 3 | `./configurations/trade/content` · `TestSettlementsFollowRepostAndUnpost` | Две накладные складываются. Перепроведение заменяет сумму и переносит долг на новую комбинацию. Старая комбинация обнуляется, после отмены обнуляется и новая. |
| 4 | `./configurations/trade/content` · `TestDocumentsTakeTheDefaultOrganization` | Для трёх документов `POST` и `POST` с `postImmediately` подставляют основную при пропуске и `null`, сохраняют явную организацию и возвращают ожидаемые 400/422 для некорректных вариантов. `PUT` черновика и `PUT /repost` проведённого документа отклоняют пропуск, `null` и `""` с сохранением прежней организации. Сервис проверяет `Create` и отказ `PostAndSave` для сохранённых версий 1 и выше. |
| 5 | `./configurations/trade/content` · `TestContractMustSuitTheDocument` | Проверены отказы при чужом контрагенте, неверном виде, валюте, пометке и договоре покупателя с отдельным плательщиком. Принимаются `other`, договор без валюты и договор плательщика. Для всех трёх черновиков модуль из `Trade().Server(...)` при `Post` повторно проверяет договор и организацию. |
| 6 | `./configurations/trade/domain/documents/{customer_order,goods_issue,goods_receipt}` · `TestValidateSettlementReferences` | `Validate` отклоняет отсутствующую и нулевую организацию, нулевой договор и нулевого плательщика у документов с этим реквизитом. |
| 7 | `./configurations/trade/domain/documents/{customer_order,goods_issue}` · `TestEffectivePayerID` | `nil` и `id.Nil()` дают покупателя. Заданная ссылка даёт плательщика. |
| 8 | `./configurations/trade/domain/documents/{goods_issue,goods_receipt}` · `TestRegisterMovementsForSettlements` | Прямой вызов `accumulation.Visitor` собирает одно движение прихода с суммой строк и четырьмя измерениями. Повтор даёт те же движения. При нулевой сумме движения расчётов отсутствуют. |
| 9 | `./configurations/trade/content` · `TestDocumentsFilledFromACustomerOrder` | Расходная получает копии организации, плательщика и договора. Приходная получает организацию без договора. Заказ не пишет движения расчётов. |
| 10 | `./configurations/trade/content` · `TestDocumentsAreScopedByOrganization` | Для трёх документов профиль B исключает A до пагинации и получает 403 на чтение, изменение A и создание с основной A. Создание в B проходит. `PUT` с `null` даёт 400, при скрытом поле запрос проходит и сохраняет B. |
| 11 | `./configurations/trade/content` · `TestSettlementMovementsFollowFieldPolicy` | Скрытие `goods.amount` закрывает сумму у обеих накладных. Скрытие `payer_id` закрывает контрагента у расходной. Политика постороннего поля сохраняет все четыре измерения и форматирование суммы. |
| 12 | `./configurations/trade/content` · `TestSeedMakesADefaultOrganization` | Платформенный сид с `trade` даёт одну основную. Пустая база получает одну организацию. Повтор сохраняет её. Демо-сид выбирает наименьший активный код только при отсутствии основной и сохраняет уже выбранную Z. Без демо-режима организация не создаётся и не назначается основной. |
| 13 | `./configurations/trade/content` · `TestTradeRunsWithoutAnAddOn` и `./configurations/automotive/content` · `TestAnAutomotiveTenantHoldsItsBase/base_refuses_a_foreign_contract_at_posting` | База мигрирует самостоятельно. Собранный стек включает модуль `trade` и возвращает 422 при проведении расходной с чужим договором. Существующие тесты `automotive` прошли. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/...` — прошла.
- `go test -short ./pkg/sdk ./configurations/trade/... ./configurations/automotive/...` — прошла.
- `golangci-lint run ./configurations/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — прошла.
- `make check-configurations` — прошли все четыре конфигурации.
- `go test -tags integration -p=1 -count=1 -v ./configurations/trade/... ./configurations/automotive/...` с `METAPUS_TEST_ADMIN_DSN` — прошла.
- `Up → Down → Up` на одноразовой БД и `git diff --check` — прошли.

Опыт N2 с временным импортом дал ожидаемый отказ:

```text
$ go test -short -count=1 ./internal/architecture/... -run '^TestSDKTestStaysInTests$'
--- FAIL: TestSDKTestStaysInTests
    sdk_boundary_test.go:145: configurations/trade/content/sdk_boundary_probe.go imports github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest/postingtest outside tests
FAIL
```

После удаления файла повторный запуск прошёл. Контрольный возврат прежнего поведения также вызвал ожидаемые отказы тестов N1, N3, N4, N5, N6 и L2.

## Отступления

- По принятому N1 расширен `pkg/sdk`, хотя исходная спецификация предусматривала прежний фасад. Добавлены только одноимённые алиасы и обёртки. `sdk.APIVersion`, `trade.APIVersion()` и `automotive.APIVersion()` установлены в `3.14.0`.

## Вопросы к архитекторам

- Нет.