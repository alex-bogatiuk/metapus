## Сделано

Реализован срез 011. Источники надстройки собираются вместе с движениями документа, проходят проверку владельца регистра и участвуют в общем контроле остатков. «Движения документа» применяют FLS по регистру и колонке. Сервис восстанавливает отсутствующие данные надстройки перед проведением сохранённого документа.

«Автобизнес» записывает рекомендации из заказов покупателя в `car_recommendations`. SDK и заявленная версия API «Автобизнеса» подняты до 4.2.0.

### Изменённые файлы

- `internal/infrastructure/http/v1/` — `auto_movements.go`, `auto_movements_test.go`, `auto_extension.go`, `auto_part_extension.go`, `auto_part_extension_test.go`, `auto_added_part.go`, `auto_registration.go`, `factory_registry.go`, `read_metadata.go`, `routes_documents.go`.
- `internal/domain/` — `posting/engine.go`, `posting/recorder.go`, `registers/accumulation/movements.go`, `registers/accumulation/control.go`, `registers/accumulation/register.go`, `registers/accumulation/addon_movements_test.go`, `registers/information/register.go`.
- `internal/configuration/` — `configuration.go`, `stack.go`, `stack_test.go`, `http_contracts.go`.
- `internal/application/readaccess/` — `movements.go`, `service.go`. Также `internal/metadata/registry.go`, `internal/infrastructure/storage/postgres/authorized_read.go`, `internal/infrastructure/storage/postgres/document_repo/extended_parts.go`.
- `pkg/sdk/` — `registry/registry.go`, `http/v1/v1.go`, `sdk.go`, `sdk_test.go`.
- `configurations/automotive/content/` — `configuration.go`, `configuration_test.go`, `register.go`, `customer_order_integration_test.go`, `recommendation_movements_integration_test.go`.
- `configurations/automotive/domain/` — `documents/customer_order_automotive/model.go`, `documents/customer_order_automotive/movements.go`, `registers/car_recommendations/record.go`. Миграция — [00005_automotive_car_recommendations.sql](/Users/alexandrbogatiuk/GolandProjects/metapus/db/configuration/automotive/00005_automotive_car_recommendations.sql).
- Тесты и помощники — `cmd/scaffold/addon_movements_integration_test.go`, `internal/architecture/addon_registers_test.go`, `configurations/trade/content/stock_integration_test.go`.
- Документация — `docs/systems/configuration-layers.md`, `docs/systems/posting-engine.md`, `docs/automotive/architecture.md`, `docs/sdk/CHANGELOG.md`.

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|---|
| 1 | Проверки при регистрации и установке | `./internal/infrastructure/http/v1` · `TestAddMovementsRegistration`<br>`./internal/configuration` · `TestAddOnMovementSourcesAreRegisteredInEachStack` | Отклоняются явная регистрация, отсутствующий документ, другой Go-тип, `nil`, недопустимый слой и чужой либо неизвестный регистр в `.Sources`. Коллизии ключей и таблиц ловятся в обоих порядках. `Extend`, `ExtendPart`, `AddPart` и два источника работают вместе. `OwnHTTPContractBundles` совпадает до и после добавления источника. |
| 2 | Один сбор, общий набор и контроль | `./internal/domain/registers/accumulation` · `TestAddOnSourcesAreCollectedOnce`, `TestAddOnWritesOnlyItsRegisters`, `TestControlPlansAddOnMovements`<br>`./internal/infrastructure/http/v1` · `TestRegisteredMovementSourceRunsOncePerPost` | Источник вызывается один раз при установке только накопления, только сведений, обоих видов или только источника. Два источника дополняют один регистр после базы. Проверены регистратор, `PostedVersion+1`, дата документа, собственный период, запрет записи по чужим ключам и общий отсортированный набор блокировок. |
| 3 | Проведение на всех путях | `./cmd/scaffold` · `TestAddOnMovementsPostWithTheBaseDocument`<br>`./internal/infrastructure/http/v1` · `TestMovementGettersLeaveDocumentSlotsUntouched` | Проверены `postImmediately`, `/post`, пакетное проведение, `/repost` с правкой и с пропуском полей, отмена и пометка проведённого документа. Go-вызовы `UpdateAndRepost` и `PostAndSave` восстанавливают шапку, строки и добавленную часть. Документ без строки расширения проводится. Ошибка источника сохраняет прежний документ и записи. Просмотр показывает оба слоя. Совпадение версии проверено для накопления, для сведений проверены регистратор и замена записей. |
| 4 | Контроль остатков надстройки | `./cmd/scaffold` · `TestAddOnMovementsAreControlled` | Расход ниже нуля, отмена прихода и уменьшение прихода при перепроведении дают `422 INSUFFICIENT_BALANCE`. Снимки подтверждают сохранение документа и прежних движений. Нехватка в базе откатывает записи надстройки. |
| 5 | Чужие регистры закрыты | `./cmd/scaffold` · `TestAddOnMovementsCannotMoveTheBase/base_acc`, `/base_info` | Попытки записи в регистр, который уже движет база, и в её регистр сведений отклоняются при проведении, перепроведении и пакетном проведении. Ответ общий, журнал содержит надстройку, регистр и документ. У черновика записей нет, у проведённого документа прежние записи сохранены. |
| 6 | FLS по регистрам | `./cmd/scaffold` · `TestAddOnMovementsFollowFieldPolicy` | Скрытие `recommendations.item_id` убирает колонку надстройки, скрытие `goods.item_id` — колонку базы. Колонка надстройки без `.Sources` скрыта при политике документа, даже если база объявляет одноимённую колонку. Без политики видны все колонки. |
| 7 | Статическая граница записи | `./internal/architecture` · `TestAddOnsDoNotWriteBaseRegisters` | Рабочий код надстроек проверяется на вызовы изменяющих методов регистров своей базы. Синтетический пример ловит все десять запрещённых методов и пропускает чтение и запись в свой регистр. Исключений нет. |
| 8 | Рекомендации «Автобизнеса» | `./configurations/automotive/content` · `TestCustomerOrderRecommendationsAreRecorded` | «В работе» и «Выполнен» с VIN дают запись на каждую строку, включая текстовую, нулевое количество и повтор номенклатуры. Проверены VIN, `line_id` и ресурсы. «Открыт», «Отменён» и заказ без VIN записей не дают. Перепроведение заменяет записи, отмена удаляет их. Движения базы совпадают с контрольным заказом, API показывает новый регистр. |
| 9 | Миграция и сверка схемы | `./configurations/automotive/content` · `TestCustomerOrderRecommendationsAreRecorded/migration round trip` | `sdktest.NewTenant` проходит сверку. Все пять миграций надстройки проходят `Up → Down → Up`. Таблица `00005` исчезает и появляется снова, схема базы доступна, у регистра нет FK. Повторный запуск мигратора проходит сверку. |
| 10 | Версии | `./pkg/sdk` · `TestCompatible`<br>`./configurations/automotive/content` · `TestAutomotiveKeepsTheConfigurationContract`<br>`./internal/configuration` · `TestAddOnMovementSourcesAreRegisteredInEachStack` | SDK и «Автобизнес» объявляют 4.2.0, Trade — 4.0.0. Принимаются 4.0.x–4.2.x, отклоняются 4.3.0 и 5.0.0. |
| 11 | Архитектурные границы | `./internal/architecture/...` · полный пакет | Проверки слоёв, конфигураций и SDK прошли. Новых исключений нет. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short` по всем пакетам из спецификации — прошёл. Дополнительно прошли тесты `./internal/domain/posting` и `./internal/domain`.
- `golangci-lint run` по пакетам спецификации и дополнительный `golangci-lint run ./...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` и `make check-configurations` — прошли для `none`, `crypto`, `trade`, `automotive`.
- `go run ./cmd/integration-test -run '^TestAddOnMovements' ./cmd/scaffold/` — прошёл на PostgreSQL `localhost:55432`.
- `go run ./cmd/integration-test -run '^TestCustomerOrderRecommendationsAreRecorded$' ./configurations/automotive/content/` — прошёл там же. Обе строки файла `integration` совпали с именами и пакетами тестов.
- Дополнительный интеграционный прогон существующих тестов регистров, контроля остатков, заказа и расширений документа — прошёл. `git diff --check` — чисто.

## Отступления

- Критерий 3 покрыт частично в части версии записей сведений. Существующий контракт `information.Recorder` хранит ID и тип регистратора без `recorder_version`. Сохранена схема `InformationDDL`, которую предписывает спецификация. Тест проверяет совпадение версии у обоих регистров накопления, а у регистра сведений — того же регистратора, замену записей при перепроведении и удаление при отмене.

## Вопросы к архитекторам

- Нужно ли добавить `recorder_version` в общий контракт `information.Recorder`, чтобы проверять версию записи сведений так же, как версию движения накопления?