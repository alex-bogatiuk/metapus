## Сделано

- `MovementSet` хранит движения по ключу регистра. `SetMovements` заменяет движения и удаляет ключ при передаче пустого значения. `Registers()` возвращает отсортированную копию ключей. [engine.go](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/domain/posting/engine.go:58)
- Движок отклоняет дубликаты имён visitor при сборке. Из `accumulation.Visitor` удалён служебный маркер, а пустое проведение логируется на уровне `Debug`. [engine.go](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/domain/posting/engine.go:159), [movements.go](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/domain/registers/accumulation/movements.go:99)
- Перевёл потребителей на новый API, удалил `cryptoposting.CryptoBalanceMovements` и поднял версию SDK и конфигураций до `5.0.0`. Обновил документацию движка и changelog. [sdk.go](/Users/alexandrbogatiuk/GolandProjects/metapus/pkg/sdk/sdk.go:30), [posting-engine.md](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/systems/posting-engine.md:8), [CHANGELOG.md](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/sdk/CHANGELOG.md:5)

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/domain/posting` · `TestMovementSetKeepsMovementsByRegister` | Нулевой набор и результат конструктора возвращают `(nil, false)` для отсутствующего ключа, `IsEmpty() == true` и `Registers() == nil`. Запись в порядке `b`, `a` даёт ключи `a`, `b`, изменение возвращённого среза ключей сохраняет их состав, повторная запись заменяет движения. `nil`, пустые и nil-срезы, пустой массив и карты удаляют ключ. После удаления последнего ключа набор снова пуст. |
| 2 | `./internal/domain/posting` · `TestNewEngineHasNoBuiltInRegisters` | При проведении и перепроведении recorder получает движения версий 1 и 2. Проверяются точный состав `Registers()`, результат `Movements()` и `IsEmpty()`. Без установленных регистров и с установленным регистром, который ничего не собрал, набор в обоих состояниях пуст. |
| 3 | `./internal/domain/posting` · `TestEngineRefusesADuplicateVisitor` | Проверяет панику при двух `AddVisitor` и при конфликте `AddVisitor` с каждым планирующим установщиком в обоих порядках. Сообщение содержит имя visitor и способы установки. Разные имена принимаются во всех пяти случаях. |
| 4 | `./internal/domain/registers/accumulation` · `TestAddOnSourcesAreCollectedOnce`, `TestControlPlansAddOnMovements` · `./internal/infrastructure/http/v1` · `TestRegisteredMovementSourceRunsOncePerPost`, `TestLowLevelRegisterInstallersSharePlanningVisitor` | `Engine.Post` вызывает источники ровно в порядке `base`, `first`, `second`. В хранилище по ключам записаны одна строка базы и две строки надстройки с ожидаемыми кодами, периодами и версией. Дополнительные тесты подтверждают однократность сбора при установке через реестр, совместной установке регистров и контроле остатков. |
| 5 | `./internal/domain/registers/accumulation` · `TestVisitorWithoutMovementsLeavesTheSetEmpty` | Проверены пять сочетаний. Без источников, с одним пустым `Source` и с одним пустым источником надстройки набор пуст. При движениях только надстройки или только базы `Registers()` содержит ровно ключ соответствующего регистра. |
| 6 | `./internal/infrastructure/storage/postgres/register_repo` · `TestNonNegativeRegister*`, `TestRecorderInformationRegisterFollowsItsDocuments`<br>`./configurations/trade/content` · `TestGoods*`, `TestCustomerOrder*`, `TestMonthClosingCostsSalesAtTheMonthsAverage`<br>`./configurations/automotive/content` · `TestCustomerOrder*`<br>`./cmd/scaffold` · `TestAddOnMovements*`, `TestAddOnPartExtension`<br>`./internal/configuration/crypto/infrastructure/storage/postgres/crypto_repo` · `TestCustodyLossV2IncompleteFinancialSetRollsBack`, `TestMerchantCreditBelowThresholdPostsAtOnce`<br>`./internal/configuration/crypto/infrastructure/crypto_worker` · `TestProviderOpeningConcurrentReplayAndIndependentApproval` | 25 тестов прошли. Проверены запись и контроль движений базы и надстройки, регистр сведений, закрытие месяца и все шесть крипто-регистров. Существующие утверждения сохранены. |
| 7 | `./pkg/sdk` · `TestCompatible`<br>`./configurations/trade/content` · `TestTradeKeepsTheConfigurationContract`<br>`./configurations/automotive/content` · `TestAutomotiveKeepsTheConfigurationContract`<br>`./internal/configuration/crypto/content` · `TestCryptoKeepsTheConfigurationContract`<br>`./internal/configuration` · `TestAnAddOnRunsOnlyOnACompatibleBase`, `TestAddOnMovementSourcesAreRegisteredInEachStack` | SDK, все конфигурации и база «Автобизнеса» объявляют `5.0.0`. Принимаются `5.0.0` и `v5.0.7`. Отклоняются `4.2.0`, `5.1.0`, `6.0.0`, `5.0` и `five`. Проверен отказ для базы и надстройки на SDK 4.x и для надстройки на `5.1.0`. |
| 8 | `git grep` из спецификации · частично | Поиск точных старых имён в Go-коде дал пустой вывод. Штатный шаблон выдал 18 совпадений, из них два в защищённом `patterns.md` и 16 по действующему имени `GenerateCryptoBalanceMovements`. |

## Проверки

- `go build ./...`, `go vet ./...`, `go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/...` и модульный прогон по пакетам из спецификации — прошли.
- Оба прогона `golangci-lint run` из спецификации — `0 issues`.
- `go run ./cmd/http-contracts -check` и `git diff --check` — прошли.
- Шесть групп из `integration` прошли через `go test -tags integration -p=1 -count=1 -v` с тестовым PostgreSQL. Седьмая, `TestProviderOpeningConcurrentReplayAndIndependentApproval`, прошла через `go run ./cmd/integration-test`, который создаёт тестовую базу для `METAPUS_TEST_DATABASE_DSN`.

```bash
git grep -n -E 'SetExtension|GetExtension|MovementSet\.Extensions|(set|movements|empty|repeated)\.Extensions\b|accumulation\.collected|CryptoBalanceMovements\(' -- ':!docs/sdk/CHANGELOG.md' ':!.agents/consensus'
```

Код выхода `0`, 18 совпадений. С границей слова перед `CryptoBalanceMovements` и без защищённого справочника вывод пуст, код выхода `1`. [Полный вывод команды](/tmp/metapus-movement-checks.oTKLgB/git-grep.log)

## Отступления

- Песочница отклонила правку строк 137–138 в `.agents/skills`. В этих двух примерах остались старые вызовы, поэтому критерий 8 выполнен частично. [patterns.md](/Users/alexandrbogatiuk/GolandProjects/metapus/.agents/skills/metapus-architecture/references/patterns.md:137)
- Чтобы обязательный integration-lint прошёл, исправил восемь существующих замечаний в тестах `cmd/scaffold` и `crypto_repo`, включая удаление файла с единственным неиспользуемым тестовым типом. Затронутые сценарии повторно прошли.

## Вопросы к архитекторам

- Нет.