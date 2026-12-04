## Сделано

- Добавил в `trade` регистры расчётов с покупателями и поставщиками. Накладные увеличивают долг на сумму товарных строк. Перепроведение заменяет вклад документа, отмена проведения убирает его. [Регистры](/Users/alexandrbogatiuk/GolandProjects/metapus/configurations/trade/domain/registers) · [Миграции](/Users/alexandrbogatiuk/GolandProjects/metapus/db/configuration/trade)
- Добавил реквизиты расчётов, проверку организации и договора при записи и проведении, перенос реквизитов из заказа, RLS по организации и FLS движений. [Документы](/Users/alexandrbogatiuk/GolandProjects/metapus/configurations/trade/domain/documents) · [Подключение проверок](/Users/alexandrbogatiuk/GolandProjects/metapus/configurations/trade/content/settlement_parties.go)
- Обновил демо-сид, поднял версию `trade` до `1.1.0` и `APIVersion` до `3.9.0`, перегенерировал HTTP-контракты и обновил документацию. [Сид](/Users/alexandrbogatiuk/GolandProjects/metapus/configurations/trade/content/seed.go) · [Контракты](/Users/alexandrbogatiuk/GolandProjects/metapus/frontend/configuration/trade/types/generated/http-contracts.ts) · [Торговля и сервис](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/trade/README.md) · [Автобизнес](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/automotive/architecture.md)

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./configurations/trade/content` · `TestGoodsIssueOwesThePayer` | После проведения остаток равен сумме строк. Без плательщика долг относится к покупателю, с плательщиком — к нему, а продажи остаются у покупателя. Проверены договор и нулевой UUID, две организации и две валюты. |
| 2 | `./configurations/trade/content` · `TestGoodsReceiptOwesTheSupplier` | Остаток поставщика равен сумме строк с договором и без него. Один договор в двух организациях даёт отдельные остатки. |
| 3 | `./configurations/trade/content` · `TestSettlementsFollowRepostAndUnpost` | Две накладные складываются. Перепроведение меняет сумму, затем переносит её на новую комбинацию организации, договора и плательщика у расходной. Старая комбинация обнуляется, после отмены обнуляется и новая. |
| 4 | `./configurations/trade/content` · `TestDocumentsTakeTheDefaultOrganization` | Для трёх документов `POST` и `POST` с `postImmediately` подставляют основную при пропуске и `null`, сохраняют явную организацию и возвращают ожидаемые 400/422 для некорректных вариантов. `PUT` черновика и `PUT /repost` проведённого документа отклоняют пропуск, `null` и `""` с сохранением прежней организации. Сервисный тест проверяет подстановку при `Create` и отказ `PostAndSave` для сохранённого документа версии 1 и последующих версий. |
| 5 | `./configurations/trade/content` · `TestContractMustSuitTheDocument` | Проверены отказы с кодом `trade` при чужом контрагенте, неверном виде, валюте, пометке и договоре покупателя при отдельном плательщике. Принимаются `other`, договор без валюты и договор плательщика. Для каждого документа отдельный `Post` после пометки или смены стороны договора либо пометки организации оставляет черновик непроведённым. Модуль установлен через `Trade().Server(...)`. |
| 6 | `./configurations/trade/domain/documents/{customer_order,goods_issue,goods_receipt}` · `TestValidateSettlementReferences` | `Validate` возвращает 400 для отсутствующей и нулевой организации, нулевого договора и нулевого плательщика в моделях, где он есть. |
| 7 | `./configurations/trade/domain/documents/{customer_order,goods_issue}` · `TestEffectivePayerID` | `nil` и `id.Nil()` дают покупателя. Заданная ссылка даёт плательщика. |
| 8 | `./configurations/trade/domain/documents/{goods_issue,goods_receipt}` · `TestRegisterMovementsForSettlements` | Одно движение прихода содержит сумму строк и все четыре измерения. Повторный вызов даёт те же движения. При нулевой сумме движения расчётов отсутствуют. |
| 9 | `./configurations/trade/content` · `TestDocumentsFilledFromACustomerOrder` | Расходная получает организацию, плательщика и договор по значению. Изменение её ссылок сохраняет реквизиты заказа. Приходная получает организацию без договора. Сам заказ не пишет движения расчётов. |
| 10 | `./configurations/trade/content` · `TestDocumentsAreScopedByOrganization` | Для всех трёх документов профиль B исключает A до пагинации, получает 403 на чтение и изменение A и на создание с основной A. Создание в B проходит. `PUT` с `null` даёт 400, а при скрытой организации проходит и сохраняет B. |
| 11 | `./configurations/trade/content` · `TestSettlementMovementsFollowFieldPolicy` | У обеих накладных скрытие `goods.amount` закрывает сумму движения. У расходной скрытие `payer_id` закрывает контрагента. Скрытие постороннего поля сохраняет все четыре измерения и форматирование суммы в валюте документа. |
| 12 | `./configurations/trade/content` · `TestSeedMakesADefaultOrganization` | После платформенного сида и `trade` есть одна активная основная. На пустой базе демо-сид создаёт одну, при наличии активных выбирает наименьший код. Повтор сохраняет ту же организацию, без демо-режима создание и назначение основной не происходят. |
| 13 | `./configurations/trade/content` · `TestTradeRunsWithoutAnAddOn`; `./configurations/automotive/content` · `TestAnAutomotiveTenantHoldsItsBase/base_refuses_a_foreign_contract_at_posting` | База мигрирует самостоятельно. Собранный стек `automotive` включает модуль проведения `trade` и возвращает 422 при проведении расходной с чужим договором. Существующие тесты надстройки прошли. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошла.
- `go test -short ./internal/architecture/...` — прошла.
- `go test -short ./configurations/trade/... ./configurations/automotive/...` — прошла.
- `golangci-lint run ./configurations/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — прошла.
- `make check-configurations` — прошли сборки и проверка типов всех четырёх конфигураций.
- `go test -tags integration -p=1 -count=1 -v ./configurations/trade/... ./configurations/automotive/...` с `METAPUS_TEST_ADMIN_DSN` — прошла.
- Миграции `trade` на одноразовой БД прошли цикл `Up → Down → Up`. Таблицы расчётов удалились при откате и появились после повторного применения.

## Отступления

- В `BeforeCreate` добавил проверку существования документа при пустой организации и версии `≤ 1`. Свежесохранённый черновик тоже имеет версию 1, поэтому одной проверки версии для `PostAndSave` недостаточно.
- Добавил адаптеры в `pkg/sdk/sdktest` для проверки сборки стека, профиля доступа и движений. Они нужны тестам, чтобы вызывать платформенные механизмы через SDK.
- Внешний план выхода на уровень УНФ недоступен. Сверил реализацию с согласованной спецификацией и локальным планом в `docs/automotive/architecture.md`.

## Вопросы к архитекторам

- Нет.