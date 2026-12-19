# 039 — Остатки публичного API без потребителей

> План: сводный аудит ядра №1, раздел «Требуют продуктового решения» · Статус: agreed (раунд 2)

## Зачем
Аудит ядра нашёл четыре места публичного API, у которых нет рабочих потребителей. P0 и P2 аудита уже удалены (коммиты `d48f30cc`, `ab90a4a0`, SDK 10.0.0 ещё не опубликован). По этим четырём нужен выбор, поэтому пользователь просил решить их вместе с архитектором ERP:

- **A.** `metadata.EntityActionUI.ListRow` — размещение действия в строке списка.
- **B.** `posting.Engine.OnBeforePost` / `OnAfterPost` — хуки до транзакции проведения и после commit.
- **C.** Методы `entity.Attributes` (типизированные геттеры JSONB-реквизитов).
- **D.** Глобальный `FormatDurationAsNano(true)` в `internal/core/json` против явного формата у каждого поля.

Решение по всем четырём — удалить (по D — глобальный флаг; длительность пересекает JSON только явным полем с единицей).

Проект на стадии MVP: клиентов и опубликованного SDK нет, совместимость со старым API не держим. Механизм «впрок» без второго потребителя не строим (`metapus-architecture`).

## Что входит

### A. `EntityActionUI.ListRow` — удалить
- Факты: `internal/metadata/registry.go:88`. Ни одна регистрация действия не ставит `ListRow: true`: три действия крипто ставят `FormToolbar` (`configurations/crypto/content/document_registrations.go:174,176,594`). Фронтенд рисует действия только в `formToolbar` и `toolbarMenu` (`frontend/components/shared/auto-form.tsx:168,1137,1141`), рендерера для строки списка нет.
- Изменение: удалить поле, перегенерировать контракты (`MetadataEntityActionUI` в `frontend/types/generated/http-contracts.ts` и Zod-схема). Если действия строк списка понадобятся, их добавят вместе с рендерером в `DataTable`.

### B. `OnBeforePost` / `OnAfterPost` — удалить
- Факты: `internal/domain/posting/engine.go:213–231`, поля `beforePost`, `afterPost` (126–127), вызовы — 273 и 409–419. Рабочих регистраций 0. `OnBeforePost` вызывают два интеграционных теста как точку подмены документа перед проведением: `internal/infrastructure/http/v1/typed_ref_integration_test.go:661` (`TestTypedRefRecorderRuleStored`) и `:814` (`TestTypedRefInvalidMovementHTTP`). `OnAfterPost` не вызывает никто.
- Рабочие механизмы на те же нужды уже есть:
  - проверка до проведения без обращения к базе — `Postable.CanPost` (→ `Validate`) и CEL-правило `"post"`. `BaseDocumentService.Post` хуков `HookRegistry` не вызывает (`document_service.go:402–421`, `repository.go:122–136`);
  - проверки с базой и проверки надстроек — `Engine.ValidateInTransaction`, внутри транзакции после блокировки. Рабочие регистрации: `configurations/trade/content/settlement_parties.go:53`, `configurations/crypto/.../cryptoregisters/module.go:57`; надстройки подключаются через `Server.PostingModules` (`internal/configuration/stack.go:236`);
  - надёжная реакция после проведения — событие `posted` в outbox. Его пишут все документы `AutoDocument` (коммит `0b754c94`) и собственные регистрации с `WithOutboxEvents`. Часть собственных регистраций крипто (`document_registrations.go:145,181,218,610`) outbox не подключает; у них свой доменный outbox там, где он нужен;
  - локальный внутрипроцессный коллбэк — `tx.OnCommit` из активной транзакции сервиса или команды (`tx/commit.go:26–30`) либо `RegisterRecorder`. Отдельной точки подписки на `Engine` нет. Если понадобится типизированный post-commit хук документа, его место — `BaseDocumentService`/`HookRegistry[T]` с `recover()`, как `document_completion.go:36–40`, а не `Engine`.
- Изменение: удалить оба метода, поля, вызовы и упоминания в комментарии `PostHook`. `PostHook` остаётся: его принимает `ValidateInTransaction`. Два теста переписать без `OnBeforePost`. Что именно они проверяют, сохраняется (см. критерий B2).
- Как переписать тесты. Оба вызывают `f.svc.Post` или `POST /docs/:id/post`, которые заново читают `*pairDoc` из базы, поэтому тестовые поля `register`, `move`, `invalid` надо выставить у экземпляра, который получает движок. Подмену делает сам тестовый тип: перехватчик в `pairFixture` (по ID документа или через `context.Context`), который вызывает `pairDoc.CanPost(ctx)` и затем делегирует `d.Document.CanPost(ctx)`. Так мутируется только экземпляр, переданный в `PostStored` (`engine.go:268`), а перечитанный для `CheckRecorder` `saved` (`engine.go:397`) остаётся как в базе. Нельзя:
  - переносить подмену в `ValidateInTransaction`: `planningVisitor.CollectMovements` (`engine.go:321`) вызывает `pairDoc.RegisterMovements` раньше валидаторов (`engine.go:335`), и пустой `d.register` даст панику;
  - подменять строку в `WrapRepository`/`GetByID`: повторное чтение на `engine.go:397` увидит подменённую строку, и тест «unsaved line» перестанет что-либо доказывать.
  Тестовые хуки в рабочий код не добавляются.

### C. Методы `entity.Attributes` — удалить все одиннадцать
- Факты: `internal/core/entity/attributes.go`. Методы `GetString`, `GetStringOr`, `GetInt`, `GetFloat`, `GetDecimal`, `GetBool`, `GetMap`, `Has`, `Set`, `Delete`, `Clone`. Опыт Lead: файл без этих методов (и без импортов `maps`, `decimal`) проходит `go vet ./...` и `go vet -tags integration ./...` без единой ошибки, то есть вызовов нет нигде, включая тесты.
- Сам тип `Attributes` нужен: это JSONB-реквизит `BaseEntity.Attributes` (`internal/core/entity/base.go:35`), его используют DTO крипто. `Scan` и `Value` остаются (pgx, сохранение точности чисел через `json.Number`).
- Тем же решением удаляются `BaseEntity.GetAttribute` и `BaseEntity.SetAttribute` (`internal/core/entity/base.go:100–114`): рабочих вызовов 0, один тест (`crypto_integration_repo/rpc_configuration_integration_test.go:42`) переходит на прямое присваивание `e.Attributes["operatorNote"] = …`, как `auto_registration_test.go:123`. Через встраивание оба метода видны у `pkg/sdk/entity.Catalog` и `Document`.
- Изменение: удалить одиннадцать методов и два метода `BaseEntity`, поправить комментарий типа («type-safe accessors») в `internal/core/entity/attributes.go` и в фасаде `pkg/sdk/entity/entity.go:67`. Прикладной код читает JSONB-реквизиты как `map[string]any`; типизированные дополнительные реквизиты объявляются через `registry.Extend`/`ExtendPart`/`AddPart`.

### D. Формат `time.Duration` — убрать глобальный флаг; длительность не пересекает JSON неявно
- Факты: `internal/core/json/json.go:47–49` задаёт `jsonv1.FormatDurationAsNano(true)` для всего JSON приложения. В `encoding/json/v2` (Go 1.27) у `time.Duration` нет представления по умолчанию: без флага маршалинг возвращает ошибку `no default representation` (`$GOROOT/src/encoding/json/v2/arshal_time.go:53–61,85–93`).
- **Опции тега `format:` в Go 1.27 нет.** Её убрали из первого выпуска `encoding/json/v2` (go.dev/issue/79071) в ожидании типизированных тегов структур (go.dev/issue/74472). Включить её можно только внутренним экспериментальным маркером `ExperimentalSupportFormatTag` (`$GOROOT/src/encoding/json/internal/jsonopts/options_format.go:9–60`), который «будет удалён в будущем». Без маркера поле с `format:` даёт ошибку (`arshal_default.go:1132,1310`). Раунд 1 этого не учёл (spec_gap Lead и Neon); цикл 1 включил маркер подделкой внутреннего интерфейса — так делать нельзя.
- Опыт Lead (раунд 1): без флага `go test -short ./...` и интеграционные тесты 82 пакетов (`./configurations/crypto/...`, `./internal/infrastructure/http/v1/...`, `./internal/infrastructure/storage/postgres/...`, `./internal/bootstrap/...`, `./cmd/crypto-server/...`) падают только в тестах самого флага: `TestDurationEncodesAsNanoseconds`, `TestRegisterJSONCodecsUsesProductV2Semantics`, `TestConnectTenantBindsTheTenantDatabase`. Ни HTTP, ни JSONB длительности не передают: крипто отдаёт и хранит секунды (`cryptodto/crypto_network.go`, `crypto_repo/network_policy.go:222,246`). Четыре доменных поля с json-тегом (`network_policy.go:46,76,78`, `resource_provider.go:70`) не сериализуются нигде (`grep` по `json.Marshal`/JSONB и тот же опыт).
- Флаг маскирует ошибку контракта: `contracts/generator.go:314–316` видит `time.Duration` как `int64` и выпускает безразмерный `number`, который в JS теряет точность после 2^53−1 нс (≈104 дня).
- Изменение:
  - удалить `jsonv1.FormatDurationAsNano(true)` из `defaultOpts`; никаких опций `format:` и маркеров. Поправить комментарий пакета (`json.go:11–13`) и `docs/reference/json-contracts.md:25`;
  - правило: длительность пересекает JSON только явным полем-числом с единицей в имени (`…Seconds`, `…Ms`), как `retryDelaySeconds` в DTO крипто и колонки `*_seconds`. Поле типа `time.Duration` (а также `*time.Duration`, `[]time.Duration`, `map[K]time.Duration`) в структуре, где хотя бы одно поле имеет json-тег, обязано иметь `json:"-"`;
  - у трёх доменных структур крипто с длительностями — `NetworkPolicy`, `ExternalResourcePolicy` (`network_policy.go`), `ExternalResourceCapabilities` (`resource_provider.go`) — снимаются все json-теги. Они нигде не сериализуются, у HTTP свои DTO (`cryptodto/crypto_network.go:58–126`), соседи `NetworkPolicyPatch`, `FeeReservation` уже без тегов. Случайная сериализация тогда падает ошибкой на длительности (fail-closed), а не теряет её молча, как с `json:"-"`. `NetworkRuntimeStatus` и типы его элементов теги сохраняют: их читают из JSONB (`crypto_repo/network_policy.go:131–143`). `NetworkPolicyState` и `FeeFundingPolicy` не меняются;
  - архитектурный тест в `internal/architecture` проверяет правило на непроверочных `.go` файлах основного модуля (`vault-plugins`, `vault-sign-plugins` — отдельные модули, не трогает):
    - проверяются только экспортируемые поля и встроенные `time.Duration`/`*time.Duration`; неэкспортируемое поле JSON не сериализует;
    - тип поля обходится рекурсивно: указатель, срез и массив (в том числе `[N]T`), ключ и значение map, аргументы generic-типа (`*ast.IndexExpr`, `*ast.IndexListExpr`, например `httpvalue.Optional[time.Duration]`); `func` и `chan` пропускаются;
    - поля в структурах без json-тегов (конфигурации процессов) не проверяются: их сериализация упадёт ошибкой, а не исказит значение;
    - в том же обходе запрещено упоминание `ExperimentalSupportFormatTag` и `FormatDurationAsNano` во всём основном модуле;
  - три теста формата переписать: маршалинг и чтение `time.Duration` без тега `json:"-"` возвращают ошибку, в том числе через pgx JSONB; число секунд в поле `int64` проходит туда и обратно.

## Что не входит
- Действия строк списка, хуки «до» и «после» проведения как новые возможности — только при появлении потребителя.
- Слаки, Rocket.Chat, входящие webhook — отдельная задача (решение пользователя: реализовать).
- Пересмотр формата длительностей в HTTP-ответах крипто: они уже в секундах.

## Решения
- Все изменения — в слоях `core`, `domain`, `metadata`; новых зависимостей нет.
- `pkg/sdk`: `metadata.EntityActionUI`, `posting.Engine`, `entity.Attributes` — алиасы, их набор полей и методов меняется. SDK 10.0.0 не опубликован, поэтому изменения дописываются в его раздел `docs/sdk/CHANGELOG.md`, версия не меняется.

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции трёх историй, существующие данные | не затрагивает: схема не меняется; JSONB `attributes` хранится как раньше. D: ни одна JSONB-колонка не хранит `time.Duration` (опыт); политики крипто хранят секунды в колонках |
| HTTP API, `null`/пропуск поля, сгенерированные контракты | A: из `ui` действия уходит `listRow` (сервер его никогда не отдавал: `omitzero`, значение всегда `false`); перегенерация `http-contracts`. D: ни один DTO длительность не передаёт (опыт); новая длительность в DTO без явной проекции роняет `http-contracts -check` |
| Формы и списки фронта | не затрагивает: `listRow` фронт не читает |
| Права: роли, FLS, RLS | не затрагивает: ни один из механизмов не участвует в проверке прав |
| Фильтры, поиск, `isNull` | не затрагивает |
| Поиск ссылок, связанные документы | не затрагивает |
| Удаление помеченных | не затрагивает |
| Загрузка и выгрузка XLSX | не затрагивает: импорт не использует методы `Attributes` |
| Проведение, перепроведение, регистры | B: из `Engine.Post` уходят два пустых цикла хуков. Порядок проведения, блокировка, `ValidateInTransaction`, контроль остатков не меняются |
| Хуки, outbox, автоматизации | B: реакция после проведения — событие `posted` outbox (есть у всех документов с `0b754c94`) и `tx.OnCommit` |
| Отчёты | не затрагивает |
| Печатные формы | не затрагивает |
| Транзакции и конкурентная запись | B: хуки до транзакции не держали блокировок; удаление ничего не меняет в транзакции проведения |
| Многоарендность | не затрагивает |
| `pkg/sdk` | меняются поля и методы алиасов `metadata.EntityActionUI`, `posting.Engine`, `entity.Attributes`; раздел 10.0.0 CHANGELOG |

## Файлы
| Файл | Что |
|---|---|
| `internal/metadata/registry.go` | удалить `EntityActionUI.ListRow` |
| `frontend/types/generated/http-contracts.ts`, `frontend/lib/generated/http-contract-schemas.ts` | перегенерировать (`go run ./cmd/http-contracts`) |
| `internal/domain/posting/engine.go` | удалить `OnBeforePost`, `OnAfterPost`, поля и вызовы; поправить комментарий `PostHook` |
| `internal/infrastructure/http/v1/typed_ref_integration_test.go` | две точки подмены без `OnBeforePost` |
| `internal/core/entity/attributes.go` | удалить одиннадцать методов, импорты `maps`, `decimal`; поправить комментарий типа |
| `internal/core/entity/base.go` | удалить `GetAttribute`, `SetAttribute` |
| `pkg/sdk/entity/entity.go` | комментарий алиаса `Attributes` |
| `configurations/crypto/infrastructure/storage/postgres/crypto_integration_repo/rpc_configuration_integration_test.go` | строка 42: прямое присваивание вместо `SetAttribute` |
| `docs/sdk/CHANGELOG.md` | раздел 10.0.0: три пункта |
| `docs/systems/posting-engine.md` | раздел 2: действующие механизмы вместо before/after-post hooks |
| `internal/core/json/json.go`, `docs/reference/json-contracts.md` | без глобального флага и без `format:`; правило «длительность — явное поле с единицей» |
| `configurations/crypto/domain/crypto/network_policy.go`, `resource_provider.go` | снять json-теги с `NetworkPolicy`, `ExternalResourcePolicy`, `ExternalResourceCapabilities` |
| `internal/architecture/json_duration_test.go` | новый: архитектурный тест (D3, D4) |
| `internal/core/json/json_test.go`, `internal/infrastructure/storage/postgres/json_codec_test.go`, `connect_tenant_integration_test.go` | тесты формата длительностей |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| A1 | Метаданные действия не несут `listRow` | `./internal/metadata` · `TestEntityActionUIPublishesOnlyRenderedPlacements` | JSON `EntityActionUI{FormToolbar: true, ToolbarMenu: true}` равен `{"formToolbar":true,"toolbarMenu":true}`; `json.UnmarshalStrict` `{"listRow":true}` в `EntityActionUI` возвращает ошибку (с полем `ListRow` тест падает) |
| A2 | Контракты фронта совпадают с Go | `go run ./cmd/http-contracts -check` | проверка проходит; в `MetadataEntityActionUI` нет `listRow` |
| B1 | Проведение работает без хуков до и после | существующие тесты `./internal/domain/posting/...` | проходят без изменений |
| B2 | Тесты составных ссылок проверяют то же, что раньше | `./internal/infrastructure/http/v1` · `TestTypedRefRecorderRuleStored`, `TestTypedRefInvalidMovementHTTP` | первый: движение, цель которого заменена после записи документа, отклоняется с `pair_register.target` и документ остаётся непроведённым; второй: пустая и запрещённая цель составной ссылки отклоняются по HTTP с тем же статусом и текстом, что сейчас. Оба идут через `f.svc.Post` и `POST /docs/:id/post`; подмена — в `pairDoc.CanPost`, рабочий код тестовых хуков не получает |
| C1 | `Attributes` хранится и читается как раньше | `./internal/core/entity` · новый `TestAttributesScanPreservesNumbers` | `Scan` JSONB `{"n":12345678901234567890.123}` из `[]byte` и из `string` даёт `json.Number`, байты `Value()` содержат `12345678901234567890.123` без округления; входы `nil`, `""`, `[]byte{}` дают то поведение, что сейчас (тест фиксирует его) |
| D1 | `time.Duration` без `json:"-"` не сериализуется | `./internal/core/json` · `TestDurationHasNoDefaultJSONForm` | `Marshal` и `Unmarshal` структуры с `Wait time.Duration \`json:"wait"\`` возвращают ошибку `no default representation`; поле `WaitSeconds int64 \`json:"waitSeconds"\`` проходит туда и обратно; поле с `json:"-"` пропускается |
| D2 | JSONB через pgx следует тому же правилу | `./internal/infrastructure/storage/postgres` · `TestRegisterJSONCodecsUsesProductV2Semantics`; интеграционный `TestConnectTenantBindsTheTenantDatabase` | кодек pgx возвращает ошибку на `time.Duration` без `json:"-"`; поле секунд `int64` пишется в JSONB числом и читается обратно |
| D3 | Новое поле `Duration` в JSON-структуре ловится при сборке | `./internal/architecture` · `TestDurationFieldsStayOutOfJSON` | на текущем коде зелёный; подтест на фикстуре: в структуре с json-тегом экспортируемое поле `time.Duration`, `*time.Duration`, `[]*time.Duration`, `[2]time.Duration`, `map[string]*time.Duration`, `map[time.Duration]string`, `Optional[time.Duration]` без `json:"-"` (в том числе без тега и с `format:…`) — нарушение с файлом и полем; `json:"-"`, неэкспортируемое поле и структура без json-тегов — не нарушение |
| D4 | В основном модуле нет экспериментальных маркеров JSON | `./internal/architecture` · тот же тест, подтест | ни один непроверочный `.go` файл основного модуля не содержит `ExperimentalSupportFormatTag` и `FormatDurationAsNano`; фикстура с маркером — нарушение |
| D5 | Политики крипто не сериализуются молча | `./configurations/crypto/domain/crypto` · `TestNetworkPolicyIsNotAJSONModel` | `json.Marshal(NetworkPolicy{RetryDelay: time.Second})` и `ExternalResourceCapabilities{DefaultDuration: time.Hour}` возвращают ошибку; тест цикла 1 `TestNetworkPolicyDurationsUseISO8601` удаляется |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/...
go test -short ./internal/metadata/... ./internal/domain/posting/... ./internal/core/entity/... ./internal/core/json/... ./internal/infrastructure/storage/postgres/ ./configurations/crypto/domain/crypto/
golangci-lint run ./internal/metadata/... ./internal/domain/posting/... ./internal/core/entity/...
go run ./cmd/http-contracts -check
```

Интеграционные тесты (файл `integration`):
```bash
METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable \
  go test -tags integration -p=1 -count=1 -v -run 'TestTypedRef' ./internal/infrastructure/http/v1/
  go test -tags integration -p=1 -count=1 -v -run 'TestConnectTenantBindsTheTenantDatabase|TestRPCManagement' ./internal/infrastructure/storage/postgres/ ./configurations/crypto/infrastructure/storage/postgres/crypto_integration_repo/
```

## Документация
- `docs/sdk/CHANGELOG.md`, раздел 10.0.0: удалены `EntityActionUI.ListRow`, `Engine.OnBeforePost`/`OnAfterPost` (замены — как в разделе B), методы `Attributes`, `BaseEntity.GetAttribute`/`SetAttribute`.
- `docs/systems/posting-engine.md:100,107` (раздел 2 «Транзакционная граница»): убрать before-post и after-post hooks; назвать действующие механизмы из раздела B.
- `internal/core/json/json.go` (комментарий пакета) и `docs/reference/json-contracts.md:25`: глобальных исключений v1 нет; `time.Duration` в JSON не попадает, длительность передаётся явным полем-числом с единицей в имени.
- `docs/sdk/CHANGELOG.md`, раздел 10.0.0: `json` больше не кодирует `time.Duration` наносекундами по умолчанию.
