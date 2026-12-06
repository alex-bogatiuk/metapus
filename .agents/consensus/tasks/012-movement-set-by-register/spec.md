# 012 — Набор движений по регистрам: имя и только движения

> План: группа 6 чистки (`.agents/consensus/tasks/010-command-boundaries/spec.md`, «Что не входит»), вопрос «имя `MovementSet.Extensions`» · Статус: agreed

## Зачем
`posting.MovementSet` хранит движения **всех** регистров документа: декларативных регистров накопления и сведений, регистров надстройки, крипто-регистров. Поле называется `Extensions`, методы — `SetExtension` и `GetExtension`: имя осталось с тех пор, когда в карте лежали только «расширяющие» регистры, а у регистров базы были свои поля (`SettlementMovements` удалено в SDK 4.0.0). После задачи 011 в той же платформе есть настоящие расширения документа (`Extension`, `PartExtension`, `AddedPart` надстройки), и `set.GetExtension("stock")` читается как «данные надстройки», а это движения склада.

Кроме того, `accumulation.Visitor` кладёт в ту же карту служебный маркер `"accumulation.collected" → true`, чтобы не собирать движения дважды. Карта движений содержит значение, которое не является движениями регистра, и `MovementSet.IsEmpty()` после сбора без единого движения возвращает `false`. Однократность сбора — правило движка, а не состояние набора: его держит движок.

Потребители — все, кто пишет регистры: платформа, базы (`trade`, крипто), надстройка «Автобизнес» (`automotive`), расширения.

## Что входит
- `posting.MovementSet` (`internal/domain/posting/engine.go`):
  - карта становится неэкспортируемой (`byRegister map[string]any`);
  - `SetExtension(name, data)` → `SetMovements(register string, movements any)`. Заменяет движения регистра. Значение `nil` или пустой срез/массив/карта (длина 0, через `reflect`) **удаляет** ключ; опустевшая карта обнуляется (`byRegister = nil`), как у нулевого `MovementSet{}`. Набор содержит только регистры с движениями;
  - `GetExtension(name)` → `Movements(register string) (any, bool)`;
  - `IsEmpty()` остаётся: истина, когда ни один регистр не получил движений;
  - новый `Registers() []string` — отсортированная копия ключей, `nil` у пустого набора: доменные тесты конфигураций проверяют «документ двинул ровно регистры A и B»;
  - комментарии типа и методов говорят «движения регистра по его ключу».
- Однократность сбора держит движок (`internal/domain/posting/engine.go`):
  - `AddVisitor(v)` паникует, если у движка уже есть visitor с тем же `Name()` — в `e.visitors` или в слоте планирующего visitor;
  - `InstallDefaultPlanningVisitor` и `InstallRegistryPlanningVisitor` паникуют, если в `e.visitors` уже есть visitor с именем устанавливаемого;
  - сообщение называет имя visitor и говорит, что общий visitor регистров ставится установщиками (`InstallRegisters`, `accumulation.Install`, `information.Install`), а не `AddVisitor`.
  Ошибка конфигурации обнаруживается при сборке движка (старт процесса), а не на проведении.
- Маркер `_collected` удаляется из `accumulation.Visitor.CollectMovements`, вместе с ранним выходом по нему. Комментарий `Visitor`: ставится только установщиками; прямой повторный вызов `CollectMovements` на одном наборе повторно вызывает источники и перезаписывает только ключи последнего сбора — это ответственность вызывающего.
- Уровень лога «document generated no movements» в `Post` — `Debug` вместо `Warn`: проведение без движений штатно (заказ в статусе «Открыт», закрытие пустого месяца, операция сети с нулевой комиссией), а без маркера предупреждение писалось бы на каждом таком проведении, в том числе пакетном.
- Все вызовы переименованы: платформа (`accumulation`, `information`, `control.go`, `posting`), крипто (`cryptoposting`, интеграционные тесты), `trade` (тесты моделей), `cmd/scaffold` (интеграционный тест), тесты платформы.
- Мёртвая экспортируемая `cryptoposting.CryptoBalanceMovements` (не вызывается нигде) удаляется.
- Комментарий `RegisterVisitor` (`internal/domain/posting/visitor.go`): visitor **заменяет** движения своего регистра в наборе, а не добавляет; комментарий `RegisterRecorder` (`recorder.go`) — новые имена.
- `pkg/sdk`:
  - комментарий алиаса `posting.MovementSet` (`pkg/sdk/posting/posting.go`) называет новые методы;
  - `sdk.APIVersion` → `5.0.0`: изменён экспортируемый API (`README.md` «Версионирование», дорелизное правило: сразу мажорная, без `Deprecated`);
  - раздел `5.0.0` в `docs/sdk/CHANGELOG.md` (см. «Документация»).
- Все конфигурации репозитория объявляют `APIVersion() == "5.0.0"`: `trade`, `automotive`, крипто; их тесты версии это проверяют.
- Тесты с номерами версий SDK 4.x:
  - `pkg/sdk/sdk_test.go` `TestCompatible`: `APIVersion == "5.0.0"`; приняты `5.0.0`, `v5.0.7`; отвергнуты `4.2.0`, `5.1.0`, `6.0.0` и невалидные (`5.0`, `five`);
  - `internal/configuration/stack_test.go`: таблица `TestAnAddOnRunsOnlyOnACompatibleBase` (совместимые — 5.x, «на старой мажорной версии» — 4.x) и `TestAddOnMovementSourcesAreRegisteredInEachStack` (`shop.apiVersion` `"4.2.0"` → `sdk.APIVersion`, `"4.3.0"` → `"5.1.0"`);
  - `internal/configuration/none/none_test.go` уже сравнивает с `sdk.APIVersion` и не меняется.
- Документация: `docs/systems/posting-engine.md`, `.agents/skills/metapus-architecture/references/patterns.md` (строки 137–138, `set.SetExtension`/`set.GetExtension`).

## Что не входит
- Типизированный доступ к движениям (`MovementsOf[T](set, key) ([]T, bool)`). Точек чтения около дюжины, и обобщение разумно, но это добавление API: отдельно, минорной версией 5.x.
- Изменение порядка visitor/recorder и планирующего слота (`InstallDefaultPlanningVisitor`, `InstallRegistryPlanningVisitor`) сверх проверки дубликата имени.
- Ключи регистров (`_cryptoBalanceExtKey` и др. в `cryptoposting`): строки-значения не меняются. Переименование констант в `…Key` допустимо, но тогда тесты из `integration` должны пройти (они покрывают все шесть регистров).
- Остальная группа 6 (кодеки JSON v1, версия evidence, перенос крипто) — следующие задачи.

## Решения
- **Где.** Механизм проведения — платформа (`internal/domain/posting`), наружу — алиас `pkg/sdk/posting.MovementSet`. Новых типов в `pkg/sdk` нет (`TestSDKIsAFacade`).
- **Имена.** `SetMovements` / `Movements` / `Registers` — по смыслу содержимого: «движения регистра». Ключ — ключ регистра (`Definition.Key`, `Register.Key()`, `r.Name()` у крипто-recorder). Геттеры без `Get` — по Go-стилю.
- **Карта неэкспортируемая, `Registers()` открыт.** Положить в набор можно только через `SetMovements`, а посмотреть состав — через `Registers()`; тесту не нужно лезть в поле (`require.Equal` по структуре сравнивал бы неэкспортируемую карту через `reflect`). Как в 1С `ДокументОбъект.Движения`: коллекция регистров документа доступна для чтения.
- **Пустые движения удаляют ключ.** Иначе `SetMovements("a", []T{})` делает набор непустым без движений, а интеграционный тест крипто уже «очищает» регистр пустым срезом. Длина проверяется через `reflect` (`Slice`, `Array`, `Map`); значение иного вида хранится как есть. Recorder, получивший `(nil, false)`, ничего не пишет — это уже их контракт («no-op if there are no movements of their type»).
- **Однократность — в движке, по имени visitor.** Маркер в наборе защищал от двойной установки `accumulation.Visitor`. Сейчас ни одна установка не ставит его в `e.visitors` (все три — в планирующий слот), но `Engine.AddVisitor` и `accumulation.Visitor` публичны в SDK. Повторный сбор не безобиден: `MonthClosing.RegisterMovements` читает БД, а второй проход после `reverseAllMovements` дал бы комбинации, не вошедшие ни в advisory-блокировки, ни в контроль `NonNegative`. Проверка имени при сборке движка закрывает этот путь целиком и сразу при старте; маркер закрывал только `accumulation.Visitor`. Имена visitor уже уникальны: `accumulation` и шесть ключей крипто-регистров, а крипто ставит их в разные движки (`cryptoregisters.InstallPosting`, `cryptohttp.registerUnidentifiedReceiptRoutes`).
- **SDK 5.0.0.** Методы алиаса — часть публичного API, переименование и паника на дубликате — несовместимые изменения. Прецедент — 4.0.0 (удаление `SettlementMovements`, `AddSettlement`): дорелизное правило, все конфигурации репозитория переходят сразу. Отвергнуто: оставить старые методы обёртками — слой совместимости без клиентов (`.agents/rules/GLOBAL.md` §0).
- **Отвергнуто: оставить имя `Extensions`, поправив только комментарии.** Имя конфликтует с расширениями документа надстройки (`Extension`, `doc.Extensions`) в одном и том же коде проведения (`customer_order_automotive`, `auto_extension.go`).

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции трёх историй (`db/migrations/README.md`), существующие данные и объекты без новых строк | Не затрагивает: набор движений живёт в памяти одного проведения, схема и данные не меняются |
| HTTP API: тела запросов и ответов, пропуск поля / `null` / пустое значение, сгенерированные контракты фронта (`http-contracts`) | Не затрагивает: `MovementSet` не сериализуется и не входит в DTO; `go run ./cmd/http-contracts -check` — без изменений |
| Формы и списки фронта: отображение, очистка значения, черновики форм | Не затрагивает: фронтенд не меняется |
| Права: роли, FLS (политики полей), RLS (`auth-security.md`) | Не затрагивает: политики к набору движений не применяются; проверка владельца регистра надстройки (`registerOwnershipViolation`) остаётся в visitor без изменений |
| Фильтры, поиск в списке, `isNull`/`isNotNull` (`filtering.md`) | Не затрагивает: движения читаются из таблиц регистров, не из набора |
| Поиск ссылок и связанные документы (`related-documents.md`) | Не затрагивает: работают по таблицам регистров и ссылкам документов |
| Удаление помеченных: план удаления, блокировки, циклы ссылок (`marked-deletion.md`) | Не затрагивает: план удаления читает таблицы регистров через `MovementProvider`, не набор |
| Загрузка и выгрузка XLSX (`data-import.md`) | Не затрагивает: импорт проводит документы тем же движком; поведение проведения не меняется |
| Проведение, перепроведение, отмена проведения, регистры (`posting-engine.md`) | Имена API набора; пустые движения не создают ключа; движок отвергает дубликат visitor при сборке; лог пустого проведения — `Debug`. Записанные движения, порядок блокировок, контроль остатков и сторно те же |
| Хуки, outbox, автоматизации, уведомления (`automation-engine.md`, `realtime-notifications.md`) | Не затрагивает: хуки проведения получают документ, не набор движений; `PrepareMovementsInTransaction` получает тот же набор через новые методы |
| Отчёты и дерево полей (`reporting-system.md`) | Не затрагивает: отчёты читают таблицы регистров |
| Печатные формы (`printing-system.md`) | Не затрагивает |
| Транзакции и конкурентная запись: версия объекта, блокировки (`transactions.md`) | Не затрагивает: `BeginControl` получает тот же набор (без маркера), ключи блокировок строятся по движениям регистров, маркер в них не участвовал (`control.go` читает по ключу регистра). Проверка дубликата visitor гарантирует, что блокируемые комбинации — те же, что потом записаны |
| Многоарендность (`multi-tenancy.md`) | Не затрагивает |
| `pkg/sdk`: публичный API и его версия | Несовместимое изменение методов алиаса `posting.MovementSet` и `Engine.AddVisitor` → `APIVersion` 5.0.0, раздел CHANGELOG, все конфигурации репозитория объявляют 5.0.0 |

## Файлы
| Файл | Что |
|---|---|
| `internal/domain/posting/engine.go` | изменить: `MovementSet` (закрытая карта, `SetMovements`, `Movements`, `Registers`, `IsEmpty`); проверка дубликата имени в `AddVisitor` и обоих `Install…PlanningVisitor`; лог пустого проведения — `Debug` |
| `internal/domain/posting/visitor.go`, `recorder.go` | изменить: комментарии |
| `internal/domain/posting/engine_test.go` | изменить: `TestNewEngineHasNoBuiltInRegisters` через `Movements`/`Registers`/`IsEmpty`; новые тесты набора и дубликата |
| `internal/domain/registers/accumulation/movements.go` | изменить: `SetMovements`; удалить `_collected` и ранний выход; комментарий `Visitor` |
| `internal/domain/registers/accumulation/register.go`, `control.go` | изменить: `Movements` |
| `internal/domain/registers/information/register.go` | изменить: `Movements` |
| `internal/domain/registers/accumulation/addon_movements_test.go`, `accumulation_test.go` | изменить: `TestAddOnSourcesAreCollectedOnce` → сбор через движок; комментарий `TestVisitorStampsTheDocumentsMovements`; новые имена; матрица пустого сбора |
| `internal/configuration/crypto/domain/registers/cryptoposting/*.go` | изменить: новые имена; удалить `CryptoBalanceMovements` |
| `internal/configuration/crypto/.../custody_loss_recognition_integration_test.go` | изменить: новые имена |
| `internal/configuration/crypto/content/configuration.go`, `configuration_test.go` | изменить: `APIVersion` 5.0.0 |
| `configurations/trade/content/configuration.go`, `configuration_test.go` | изменить: `APIVersion` 5.0.0 |
| `configurations/automotive/content/configuration.go`, `configuration_test.go` | изменить: `APIVersion` 5.0.0 (своя и базы) |
| `configurations/trade/domain/documents/goods_issue/model_test.go`, `goods_receipt/model_test.go` | изменить: `Movements`, `Registers` |
| `cmd/scaffold/added_part_integration_test.go` | изменить: новые имена |
| `pkg/sdk/posting/posting.go` | изменить: комментарий алиаса |
| `pkg/sdk/sdk.go`, `pkg/sdk/sdk_test.go` | изменить: `APIVersion` 5.0.0, таблица `TestCompatible` |
| `internal/configuration/stack_test.go` | изменить: версии SDK в `TestAnAddOnRunsOnlyOnACompatibleBase` и `TestAddOnMovementSourcesAreRegisteredInEachStack` |
| `docs/systems/posting-engine.md` | изменить: см. «Документация» |
| `.agents/skills/metapus-architecture/references/patterns.md` | изменить: строки 137–138, новые имена |
| `docs/sdk/CHANGELOG.md` | изменить: раздел 5.0.0 |

Список не исчерпывающий. После переименования должен быть пуст:
```bash
git grep -n -E 'SetExtension|GetExtension|MovementSet\.Extensions|(set|movements|empty|repeated)\.Extensions\b|accumulation\.collected|CryptoBalanceMovements\(' -- ':!docs/sdk/CHANGELOG.md' ':!.agents/consensus'
```

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | Набор хранит движения регистра по ключу, отдаёт их и их состав; пустые движения не создают ключа | `./internal/domain/posting` · `TestMovementSetKeepsMovementsByRegister` | на `&MovementSet{}` и `NewMovementSet()`: `Movements("a")` → `(nil, false)`, `IsEmpty()`, `Registers() == nil`; после `SetMovements("b", x)`, `SetMovements("a", y)` — `Movements` отдаёт каждое, `Registers() == ["a","b"]`, изменение возвращённого среза не меняет набор; повторный `SetMovements("a", z)` заменяет; `SetMovements("a", nil)`, `SetMovements("a", []int{})` и `SetMovements("a", []int(nil))` удаляют ключ; после удаления последнего — `IsEmpty()` и `Registers() == nil` |
| 2 | Движок передаёт собранные движения recorder при проведении и перепроведении; пустой сбор даёт пустой набор | `./internal/domain/posting` · `TestNewEngineHasNoBuiltInRegisters` | в тех же состояниях (проведение, перепроведение, пустой сбор): `Registers()` — ровно `[register.Name()]` или `nil`, `Movements` — ожидаемая версия, `IsEmpty()` соответствует |
| 3 | Движок отвергает второй visitor с тем же именем при сборке | `./internal/domain/posting` · `TestEngineRefusesADuplicateVisitor` | `require.Panics` для: два `AddVisitor` с одним именем; `AddVisitor` с именем планирующего visitor (после `InstallDefaultPlanningVisitor` и после `InstallRegistryPlanningVisitor`); `InstallDefaultPlanningVisitor`/`InstallRegistryPlanningVisitor` с именем visitor из `AddVisitor`. Разные имена — без паники |
| 4 | Источники документа и надстройки вызываются один раз за проведение | `./internal/domain/registers/accumulation` · `TestAddOnSourcesAreCollectedOnce` (переписан) | `Engine.Post` с `accumulation.Install` и источниками надстройки: порядок вызовов `["base","first","second"]` ровно один раз за проведение; движения базы и надстройки — без удвоения (длины и коды по ключам). Остальные проверки однократности: `TestRegisteredMovementSourceRunsOncePerPost`, `TestLowLevelRegisterInstallersSharePlanningVisitor`, `TestControlPlansAddOnMovements` — без изменения утверждений |
| 5 | Сбор без движений оставляет набор пустым во всех сочетаниях источников | `./internal/domain/registers/accumulation` · `TestVisitorWithoutMovementsLeavesTheSetEmpty` (таблица) | после `CollectMovements`: (а) документ без `Source` и без источников надстройки — `IsEmpty()`; (б) `Source` без записей, без надстройки — `IsEmpty()`; (в) без `Source`, источник надстройки без записей — `IsEmpty()`; (г) `Source` без записей + надстройка с записями — `Registers()` ровно регистр надстройки; (д) `Source` с записями + надстройка без записей — `Registers()` ровно регистр базы |
| 6 | Регистры базы, надстройки, сведений, закрытие месяца и все шесть крипто-регистров записываются как раньше | интеграционные из `integration` | зелёные без изменения утверждений: `TestNonNegativeRegister*`, `TestRecorderInformationRegisterFollowsItsDocuments`, `TestGoods*`, `TestCustomerOrder*` (trade, automotive), `TestMonthClosingCostsSalesAtTheMonthsAverage`, `TestAddOnMovements*`, `TestAddOnPartExtension`, `TestCustodyLossV2IncompleteFinancialSet…` (balance, platform_cost), `TestMerchantCreditBelowThreshold…` (receipt_suspense, merchant_balance, fee), `TestProviderOpeningConcurrentReplay…` (provider_balance) |
| 7 | SDK 5.0.0, конфигурации на 5.0.0, 4.x отвергается | `./pkg/sdk` · `TestCompatible`; `./configurations/trade/content`, `./configurations/automotive/content`, `./internal/configuration/crypto/content` · тесты версии; `./internal/configuration` · `TestAnAddOnRunsOnlyOnACompatibleBase`, `TestAddOnMovementSourcesAreRegisteredInEachStack` | `APIVersion == "5.0.0"`; `5.0.0`, `v5.0.7` приняты; `4.2.0`, `5.1.0`, `6.0.0`, `5.0`, `five` отвергнуты; каждая конфигурация объявляет 5.0.0, у «Автобизнеса» и база; надстройка на 5.1.0 отвергается |
| 8 | Старых имён нет | отчёт Sol | вывод `git grep` из раздела «Файлы» пуст (Sol приводит команду и вывод) |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/...
go test -short ./internal/domain/posting/... ./internal/domain/registers/... ./internal/infrastructure/http/v1/... ./pkg/sdk/... ./internal/configuration/... ./configurations/... ./cmd/scaffold/...
golangci-lint run ./internal/domain/... ./pkg/sdk/... ./internal/configuration/... ./configurations/... ./cmd/scaffold/...
golangci-lint run --build-tags integration ./internal/configuration/crypto/... ./cmd/scaffold/... ./configurations/...
go run ./cmd/http-contracts -check
git grep -n -E 'SetExtension|GetExtension|MovementSet\.Extensions|(set|movements|empty|repeated)\.Extensions\b|accumulation\.collected|CryptoBalanceMovements\(' -- ':!docs/sdk/CHANGELOG.md' ':!.agents/consensus'
```

Интеграционные тесты (файл `integration` задачи, его запускают gates):
```bash
METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable \
  go test -tags integration -p=1 -count=1 -v <аргументы из integration>
```

## Документация
- `docs/systems/posting-engine.md`:
  - §1 — «Все регистры хранят собранные движения в `MovementSet` под ключом регистра (`SetMovements`, `Movements`, `Registers`); пустые движения ключа не создают»; новый `AddVisitor` — «имя visitor уникально в движке, дубликат — паника при сборке»;
  - «Декларативные регистры» — «Один `accumulation.Visitor` … раскладывает их по ключам регистров в `MovementSet`. Он ставится установщиками в планирующий слот движка и вызывается один раз за проведение; ставить его через `AddVisitor` нельзя».
- `docs/sdk/CHANGELOG.md`, раздел `5.0.0`:
  - «Изменено: `posting.MovementSet` — `SetExtension` → `SetMovements`, `GetExtension` → `Movements`, поле `Extensions` закрыто; добавлен `Registers()`. `SetMovements` с пустыми движениями удаляет ключ, `IsEmpty()` истина, если ни один регистр не получил движений»;
  - «Изменено: `Engine.AddVisitor` и установка планирующего visitor паникуют на втором visitor с тем же `Name()`. `accumulation.Visitor` больше не хранит в наборе служебный ключ `accumulation.collected`: однократность сбора держит движок; прямой повторный `CollectMovements` на одном наборе снова вызывает источники»;
  - «Удалено: `cryptoposting.CryptoBalanceMovements`» — не входит: это пакет конфигурации, не `pkg/sdk`; в CHANGELOG не пишется;
  - «Все конфигурации репозитория объявляют SDK 5.0.0», ссылка на правило версионирования, как у 4.0.0.
- `.agents/skills/metapus-architecture/references/patterns.md`, строки 137–138: `set.SetMovements` / `set.Movements`.
