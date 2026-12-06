## Сделано

Исправлены все замечания первого цикла ревью задачи 011.

- **N1.** Visitor реестра имеет приоритет над visitor низкоуровневых установщиков. Повторный `InstallRegisters` на том же движке вызывает панику. Сервер устанавливает регистры до `PostingModules`, сохраняя прежний порядок поставщиков движений.
- **N2.** Реестр запоминает слой обычных и явно зарегистрированных документов. Для собственного документа надстройки действуют его `MovementSources()` и дополнения из `.Sources`. Для документа чужого слоя политика скрывает колонки регистра надстройки без явных зависимостей. При построении метаданных декларации проходят повторную проверку.
- **N3.** Проверка владельца включается явным флагом. `NewVisitor` отклоняет источник с пустым `Owner` или `nil` в `Generate`.
- **N4.** Архитектурный тест на `go/parser` учитывает объявления ниже места вызова, пакетные переменные из соседних файлов и переприсваивания через `=`. Множество посещённых идентификаторов останавливает циклы.
- **N5.** Повторный `.Sources` добавляет колонки и объединяет зависимости одноимённых колонок. Комментарии уточняют порядок регистрации и использование JSON-имён табличных частей.
- **N6.** Документация «Автобизнеса» и SDK описывает, как заказ формирует записи `car_recommendations`. В документации по слоям уточнено правило FLS.

### Изменённые файлы этой доработки

- `internal/domain/posting/engine.go`
- `internal/domain/registers/accumulation/` — `movements.go`, `addon_movements_test.go`
- `internal/domain/registers/information/register.go`
- `internal/infrastructure/http/v1/` — `auto_movements.go`, `auto_movements_test.go`, `auto_extension.go`, `factory_registry.go`, `read_metadata.go`, `routes_documents.go`, `routes_documents_test.go`
- `internal/architecture/addon_registers_test.go`
- `pkg/sdk/registry/registry.go`
- `docs/automotive/README.md`, `docs/automotive/architecture.md`, `docs/systems/configuration-layers.md`

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 · N2, N5 | `./internal/infrastructure/http/v1` · `TestAddMovementsRegistration`, `TestRepeatedSourcesMergeColumnDependencies`<br>`./internal/configuration` · `TestAddOnMovementSourcesAreRegisteredInEachStack` | Проверяются цель, Go-тип, функция, слой, владение и коллизии ключей и таблиц. Повторная проверка при чтении метаданных отклоняет недопустимый регистр. Повторный `.Sources` сохраняет старые и новые зависимости. Набор HTTP-контрактов совпадает до и после регистрации источника. |
| 2 · N1, N3 | `./internal/infrastructure/http/v1` · `TestRegistryPlanningVisitorTakesPrecedence`, `TestLowLevelRegisterInstallersSharePlanningVisitor`, `TestDocumentRoutesInstallRegistryBeforePostingModules`, `TestRegisteredMovementSourceRunsOncePerPost`<br>`./internal/domain/registers/accumulation` · `TestNewVisitorRejectsInvalidAddOnSources`, `TestAddOnSourcesAreCollectedOnce`, `TestAddOnWritesOnlyItsRegisters`, `TestControlPlansAddOnMovements` | Оба низкоуровневых установщика проверены до и после реестра, а также вместе без реестра. Повторная установка реестра паникует, порядок поставщиков в HTTP сохраняется. Проверены пустой владелец, `nil`-генератор, порядок и однократность сбора, общий набор движений, дата и сортировка ключей блокировок. |
| 3 | `./cmd/scaffold` · `TestAddOnMovementsPostWithTheBaseDocument`<br>`./internal/infrastructure/http/v1` · `TestMovementGettersLeaveDocumentSlotsUntouched` | Проверены создание с проведением, проведение сохранённого документа и пакетное проведение, перепроведение с правкой и с пропуском полей, отмена и пометка удаления. Go-вызовы восстанавливают шапку, строки и добавленную часть. Ошибка сохраняет прежний документ и записи. Движения накопления совпадают по версии, записи сведений заменяются по регистратору. |
| 4 | `./cmd/scaffold` · `TestAddOnMovementsAreControlled` | Расход ниже нуля, отмена прихода и уменьшение прихода при перепроведении дают `422 INSUFFICIENT_BALANCE`. Снимки подтверждают сохранение документа и прежних движений. Нехватка в базе откатывает записи надстройки. |
| 5 | `./cmd/scaffold` · `TestAddOnMovementsCannotMoveTheBase` | Запись в накопление и сведения базы отклоняется. Ответ общий, журнал содержит надстройку, регистр и документ. У черновика движений нет, у проведённого документа прежние записи сохранены. |
| 6 · N2 | `./internal/infrastructure/http/v1` · `TestAddOnRegisterMovementPoliciesFollowDocumentOwnership`<br>`./cmd/scaffold` · `TestAddOnMovementsFollowFieldPolicy` | У собственного документа действуют исходные и явные зависимости, включая совпадающую колонку. У документов базы и платформы регистр без `.Sources` скрыт при политике. Интеграционный тест проверяет независимое скрытие колонок базы и надстройки и видимость без политики. |
| 7 · N4 | `./internal/architecture` · `TestAddOnsDoNotWriteBaseRegisters/synthetic add-on` и проверка рабочего кода | Ловятся все десять изменяющих методов, в том числе через позднее объявление, соседний файл, локальное и пакетное переприсваивание. Чтение, свой регистр и локальное затенение разрешены. Исключений нет. |
| 8 | `./configurations/automotive/content` · `TestCustomerOrderRecommendationsAreRecorded` | «В работе» и «Выполнен» с VIN дают записи для каждой строки, включая текстовую, нулевое количество и повторы номенклатуры. «Открыт», «Отменён» и заказ без VIN записей не дают. Перепроведение заменяет записи, отмена удаляет их. Проверены движения базы и просмотр через API. |
| 9 | `./configurations/automotive/content` · `TestCustomerOrderRecommendationsAreRecorded/migration round trip` | `sdktest.NewTenant` проходит сверку, все пять миграций надстройки проходят `Up → Down → Up`, после чего мигратор повторно сверяет схему. |
| 10 | `./pkg/sdk` · `TestCompatible`<br>`./configurations/automotive/content` · `TestAutomotiveKeepsTheConfigurationContract` | SDK и «Автобизнес» объявляют 4.2.0, Trade — 4.0.0. Принимаются 4.0.x–4.2.x, отклоняются 4.3.0 и 5.0.0. |
| 11 | `./internal/architecture/...` · полный пакет | Проверки слоёв, конфигураций и SDK прошли. |
| N6 | Ручная сверка документации и комментариев | Устаревшие утверждения о движениях заказа удалены, поведение соответствует интеграционному тесту критерия 8. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short` по всем пакетам спецификации — прошёл.
- `golangci-lint run` по пакетам спецификации — 0 замечаний.
- `go run ./cmd/http-contracts -check` и `make check-configurations` — прошли для `none`, `crypto`, `trade` и `automotive`.
- Обе строки из файла `integration` прошли на PostgreSQL `localhost:55432` — `^TestAddOnMovements` в `./cmd/scaffold/` и `^TestCustomerOrderRecommendationsAreRecorded$` в `./configurations/automotive/content/`.
- `git diff --check` — чисто.

## Отступления

Нет. Записи `information.Recorder` заменяются по регистратору согласно решению L3. Для совпадающей колонки повторный `.Sources` сохраняет зависимости обоих объявлений, поэтому FLS проверяет все указанные поля.

## Вопросы к архитекторам

Нет.

## Исправление lint после второго цикла

В `TestAddOnsDoNotWriteBaseRegisters` объявления и использования переменных теперь сопоставляются через `go/types.Info.Defs/Uses`. Пакеты разбираются через `go/parser` с `SkipObjectResolution`. Импортёр предоставляет имена пакетов без загрузки зависимостей.

Синтетический тест проверяет поздние объявления, алиасы из соседних файлов, локальные и пакетные переприсваивания, циклы и затенение. Добавлен случай с точечным импортом регистра. Тест также проверяет рабочий код надстроек.

- `golangci-lint run --new-from-rev=HEAD ./internal/architecture/...` — 0 замечаний.
- `golangci-lint run ./internal/architecture/...` — 0 замечаний.
- `go test -short ./internal/architecture/...` — прошёл.
