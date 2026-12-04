# 005 — удаление старого регистра взаиморасчётов из платформы

> План: `docs/automotive/architecture.md#7-этапы` (срез 005 из `.agents/consensus/tasks/004-trade-settlements/spec.md`) · Статус: agreed

## Зачем
Платформа держит регистр взаиморасчётов, написанный вручную до декларативных регистров: `reg_settlement_*`, сервис, репозиторий, тип движения в `entity`, встроенные visitor и recorder в движке проведения. Ни один документ его не пишет (реализаций `GenerateSettlementMovements` нет), а взаиморасчёты ведут декларативные регистры базы `trade` из среза 004. Решение владельца: старый механизм не держать рядом с новым.

Второе решение владельца (2026-12-04): **рабочих клиентов и развёрнутого стенда нет, старый функционал поддерживать не нужно.** Поэтому срез удаляет всё сразу, без переходной миграции и без периода `Deprecated` в `pkg/sdk`, и записывает правило «до первого production-релиза» во все документы, где сейчас записано обратное, вместе с порядком перехода при первом релизе.

## Что входит
1. **Код старого регистра** удаляется: `internal/domain/registers/settlement/`, `internal/infrastructure/storage/postgres/register_repo/settlement.go`, `entity.SettlementMovement` (с `SignedAmount`), `entity.NewSettlementMovement`, `entity.SettlementBalance`.
2. **Движок проведения без встроенного регистра.** Из `internal/domain/posting` удаляются `SettlementMovementSource`, `SettlementVisitor`, `SettlementRecorder`, `NewSettlementRecorder`, `DefaultRecorders`; у `MovementSet` — поле `SettlementMovements`, методы `AddSettlement`, `TotalCount`; функция `NewMovementSetWithCapacity` и интерфейс `LineCounter`. `NewEngine` не добавляет встроенных visitors; `collectMovements` создаёт пустой набор. Комментарии переписываются: `MovementSet.Extensions` — единственный контейнер движений всех регистров (`engine.go:60-62`), порядок добавления регистра в `recorder.go:17` — через декларативный регистр или `posting.Module`, примеры `NewEngine` без `DefaultRecorders`; `router.go:82`, `factory_registry.go:26`, `http/extension/route_contract.go:9` — без settlement.
3. **Маршруты документов** (`routes_documents.go`): движок по умолчанию — `posting.NewEngine(docLocker)` без recorders; `movementProviders` начинается пустым.
4. **`BaseAccumulationRepo.DeleteMovementsByRecorder`** удаляется (единственный потребитель — старый регистр; оставшиеся пользователи — append-only регистры крипто со сторно). Комментарии `register_repo/base.go:19-22` (там же неверное обещание `GetMovementsByRecorder`) и `pkg/sdk/registers/registers.go:26-28` переписываются.
5. **Миграция:** файл `db/migrations/00004_settlement.sql` удаляется. Нумерация остальных не меняется (пропуск версии 4), `ExpectedSchemaVersion` остаётся 10.
6. **`pkg/sdk` 4.0.0:** удаляются алиас `posting.LineCounter` и метод `BaseAccumulationRepo.DeleteMovementsByRecorder` (через алиас `registers.BaseAccumulationRepo`); у алиаса `posting.MovementSet` исчезают удалённые поле и методы. `sdk.APIVersion = "4.0.0"`; `APIVersion()` конфигураций `trade`, `automotive`, `crypto` — `"4.0.0"` с обновлёнными комментариями над ними (`none` берёт `sdk.APIVersion`).
7. **«Торговля и сервис» 2.0.0:** методы `GetLineCount()` удаляются из пяти документов `trade` (`customer_order`, `goods_issue`, `goods_receipt`, `month_closing`, `price_setting`) — это удаление экспортируемых методов публичного API базы (`configurations/trade/domain`), поэтому `content.Version = "2.0.0"`, `automotive.BaseVersion() = "2.0.0"` (это заодно снимает асимметрию из замечания N3 цикла 2 среза 004), `docs/trade/README.md:90`. У `crypto_sweep` удаляются `GetLineCount` и `var _ posting.LineCounter` (`model.go:175,186`).
8. **Правила до первого production-релиза** — во всех местах, где записано обратное:
   - `db/migrations/README.md` — «Правила» (≈25: «Платформенные миграции заморожены…») и §5 (≈149-157);
   - `docs/reference/development-rules.md` §6 (≈51) и строка 24 (о legacy settlement register);
   - `docs/sdk/README.md` — «Версионирование», «Устаревание» (≈75);
   - `.agents/skills/metapus-architecture/SKILL.md` (≈118, пункт «Миграции») и `references/boundaries.md` (≈79, 112-113).

   Содержание: пока нет production-релиза, итоговая схема платформы, как и конфигураций, — в миграции, владеющей таблицей (правка, удаление файла), проверка на новой базе; базы разработчиков пересоздаются. Удаление из `pkg/sdk` — сразу мажорной версией с обновлением всех конфигураций репозитория, без `Deprecated`. После первого релиза — прежние правила. **Порядок перехода при первом релизе** (в `db/migrations/README.md` §5 и `docs/sdk/README.md`): релизный тег платформы и `sdk/vX.Y.Z`; записать baseline — максимальную версию каждой истории; добавить тест, замораживающий SHA-256 опубликованных файлов миграций (goose контрольных сумм не проверяет); ограничить запрет переходного DDL в `TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL` файлами не выше baseline и разрешить forward-only `ALTER`/`DROP` выше него; переключить `pkg/sdk` на `Deprecated` на минорную версию. Неверная фраза о «checksums» в README (≈156) заменяется этим порядком.
9. **Крипто, комментарии:** «аналог reg_settlement» убирается из `db/configuration/crypto/00006_crypto_core.sql:900,919` (комментарий и `COMMENT ON TABLE`) — дорелизная миграция конфигурации правится на месте — и из `crypto_merchant_balance/service.go:2`.
10. **Тест контракта миграций** `TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL` (`crypto_contract_test.go:217`) перестаёт ссылаться на `00004_settlement.sql`.
11. **Документация** — раздел «Документация» ниже.

## Что не входит
- Перенумерация платформенных миграций `00005`–`00010` в `00004`–`00009`: расхождение версий на всех существующих базах разработчиков ради косметики.
- Изменение `RegisterRecorder`/`RegisterVisitor` и `Extensions` у `MovementSet`: ими пользуются крипто и декларативные регистры.
- Сама заморозка при первом релизе (тест SHA-256, граница baseline в тесте контракта) — выполняется при релизе по записанному порядку.

## Решения
**Где.** Всё удаляемое — платформа (`internal/`, `db/migrations`, `pkg/sdk`). Конфигурации меняются в объявлениях версий, удалении `GetLineCount` и комментариях. Новых точек расширения нет.

**Удаление `00004` вместо новой миграции `00011`.** Production-инсталляций и стенда, который надо сохранить, нет (владелец). Поведение goose v3.27.0 на базе разработчика, где версия 4 применена, а файла нет: `Provider.Up` и `HasPending` её пропускают (`gooseutil.UpVersions`, `provider.go:392,579`, `internal/gooseutil/resolve.go:45-83`), `Provider.DownTo` ниже 4 возвращает `goose.ErrVersionNotFound` (`provider.go:459`); таблицы `reg_settlement_*` там остаются сиротами. Такие базы пересоздаются.

**Пропуск версии 4.** `dbassets.HighestVersion` и `TestExpectedSchemaVersionMatchesPlatformMigrations` смотрят на максимум; goose пропуски допускает. Полный цикл `DownTo(0) → Up` проверяет `TestRunAllFreshCryptoLifecycleSchema`.

**`pkg/sdk` 4.0.0 без периода `Deprecated`.** Удаление — несовместимое изменение, значит мажорная версия. Внешних конфигураций нет; все обновляются тем же коммитом. `sdk.Compatible` требует совпадения мажорной версии, поэтому `APIVersion()` всех конфигураций — `4.0.0`, иначе процессы не запустятся (`CheckStack` проверяет оба слоя). CHANGELOG 4.0.0 — раздел «Удалено».

**«Торговля и сервис» 2.0.0.** `docs/trade/README.md:90`: несовместимые изменения `configurations/trade/domain` поднимают мажорную версию. Правило «до релиза» отменяет период устаревания, но не версионирование: версия должна говорить правду о совместимости.

**Движок без встроенного регистра.** Сигнатура `NewEngine(docLocker, recorders...)` прежняя; встроенных visitors нет; `IsEmpty` смотрит только на `Extensions`, предупреждение «документ не дал движений» (`engine.go:286`) сохраняет смысл.

**Структурный инвариант вместо «надгробия».** Тест на имена удалённых символов не охраняет границу и сломался бы на собственных тестах среза. Вместо него — постоянное правило ERP-платформы (как в 1С, SAP, ERPNext): платформенные миграции не объявляют регистров накопления (`reg_*_movements`, `reg_*_balances`); прикладные регистры живут в конфигурациях. Сейчас в платформе остаются только регистры сведений курсов (`reg_rate_source_mappings`, `reg_exchange_rates`, `00005_platform.sql:551,567`).

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции трёх историй, существующие данные и объекты без новых строк | Платформенная история теряет `00004` (две таблицы, три функции, два триггера). Данных нет: регистр никто не пишет. Истории конфигураций не меняются, кроме текста комментариев крипто `00006`. Базы разработчиков с применённой версией 4 сохраняют таблицы-сироты, `DownTo` ниже 4 на них невозможен — они пересоздаются |
| HTTP API, сгенерированные контракты фронта | Маршрутов у регистра не было; DTO не меняются. `GET /document/<вид>/:id/movements` перестаёт опрашивать `reg_settlement_movements`; для документов с движениями только в декларативных регистрах ответ прежний. `http-contracts -check` без изменений |
| Формы и списки фронта | не затрагивает: фронт не знает регистра. В `frontend/configuration/crypto/` есть `FeeDirection "settlement"`, `ChainSettlement`, `settlementStatus`/`Id`/`Error` — это крипто-расчёты по сети, к `reg_settlement_*` отношения не имеют |
| Права: роли, FLS, RLS | не затрагивает: у регистра не было разрешений и записей в `MovementSources` |
| Фильтры, поиск в списке | не затрагивает: у регистра нет списка |
| Поиск ссылок и связанные документы | не затрагивает: `reg_settlement` в `internal/` встречается только в удаляемом репозитории и комментарии крипто |
| Удаление помеченных | не затрагивает: по той же причине |
| Загрузка и выгрузка XLSX | не затрагивает |
| Проведение, перепроведение, отмена, регистры | Движок теряет встроенные settlement visitor и recorder; порядок шагов, блокировки, `PostingController`, `ValidateInTransaction`, `Extensions` не меняются. `BaseAccumulationRepo` теряет `DeleteMovementsByRecorder`; append-only регистры крипто его не используют |
| Хуки, outbox, автоматизации, уведомления | не затрагивает |
| Отчёты и дерево полей | не затрагивает: `Dataset` для `reg_settlement_*` не регистрировался |
| Печатные формы | не затрагивает |
| Транзакции и конкурентная запись | не затрагивает: удаляемый recorder не брал блокировок |
| Многоарендность | Новые тенанты получают схему без `00004`. `ExpectedSchemaVersion` прежний (10): `CompatibleSchema` не отличит базу разработчика с сиротами и версией 4 в истории от свежей — допустимо только до первого релиза, поэтому такие базы пересоздаются |
| `pkg/sdk`: публичный API и его версия | 4.0.0: удалены `posting.LineCounter`, члены `MovementSet` (`SettlementMovements`, `AddSettlement`, `TotalCount`), `BaseAccumulationRepo.DeleteMovementsByRecorder`. Все конфигурации — `APIVersion() = 4.0.0`; `trade` 2.0.0, `automotive.BaseVersion` 2.0.0 |

## Файлы
| Файл | Что |
|---|---|
| `internal/domain/registers/settlement/` | удалить |
| `internal/infrastructure/storage/postgres/register_repo/settlement.go` | удалить |
| `internal/infrastructure/storage/postgres/register_repo/base.go` | удалить `DeleteMovementsByRecorder`, комментарий типа |
| `internal/core/entity/register.go` | удалить `SettlementMovement`, `NewSettlementMovement`, `SettlementBalance` |
| `internal/domain/posting/{engine,visitor,recorder}.go` | удалить settlement-часть, `LineCounter`, `NewMovementSetWithCapacity`, `TotalCount`; комментарии |
| `internal/domain/posting/*_test.go` | критерий 3 |
| `internal/infrastructure/http/v1/routes_documents.go`, `router.go`, `factory_registry.go`, `internal/infrastructure/http/extension/route_contract.go` | сборка движка и провайдеров; комментарии |
| `internal/infrastructure/http/v1/*_test.go` | критерий 4 |
| `internal/configuration/stack_test.go` | критерий 6 |
| `db/migrations/00004_settlement.sql` | удалить |
| `internal/infrastructure/storage/postgres/migration/crypto_contract_test.go` | убрать ссылку на `00004_settlement.sql` |
| `internal/infrastructure/storage/postgres/migration/*_integration_test.go` | критерий 1 |
| `internal/architecture/*_test.go` | критерий 7 |
| `pkg/sdk/posting/posting.go`, `pkg/sdk/registers/registers.go`, `pkg/sdk/sdk.go`, `pkg/sdk/sdk_test.go` | алиас `LineCounter` удалить, комментарий `BaseAccumulationRepo`, версия 4.0.0, `TestCompatible` |
| `configurations/trade/content/configuration.go` | `Version = "2.0.0"`, `APIVersion() = "4.0.0"`, комментарии |
| `configurations/automotive/content/configuration.go` | `APIVersion() = "4.0.0"`, `BaseVersion() = "2.0.0"`, комментарии |
| `internal/configuration/crypto/content/configuration.go` | `APIVersion() = "4.0.0"`, комментарий |
| `configurations/trade/domain/documents/{customer_order,goods_issue,goods_receipt,month_closing,price_setting}/model.go` | удалить `GetLineCount` |
| `internal/configuration/crypto/domain/documents/crypto_sweep/model.go` | удалить `GetLineCount` и `var _ posting.LineCounter` |
| `internal/configuration/crypto/domain/registers/crypto_merchant_balance/service.go` | комментарий пакета |
| `db/configuration/crypto/00006_crypto_core.sql` | комментарий и `COMMENT ON TABLE` без `reg_settlement` |
| `docs/sdk/CHANGELOG.md`, `docs/sdk/README.md` | 4.0.0 «Удалено»; правило до релиза и порядок перехода |
| `db/migrations/README.md` | «Правила», §5, таблица файлов: без `00004`, с `00010_idempotency_archive_index.sql`, пояснение пропуска версии |
| `docs/reference/development-rules.md` | §6 и строка 24 |
| `.agents/skills/metapus-architecture/SKILL.md`, `.agents/skills/metapus-architecture/references/boundaries.md` | правило до релиза |
| `docs/trade/README.md` | версия 2.0.0 (≈90) |
| `docs/METADATA.md` | строка регистра (≈878), абзац ≈886, раздел `SettlementMovement` (≈904) |
| `docs/systems/posting-engine.md` | ≈10 («settlement slice»), ≈71 (legacy settlement register) |
| `docs/howto/new-document.md` | ≈44: вместо `SettlementMovementSource` — декларативный регистр (`accumulation.Source`, `RegisterMovements`), пример `trade` |
| `docs/reference/document-register-matrix.md` | строки ≈153 и ≈182 |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | Свежая схема тенанта не содержит старого регистра; версия схемы — 10, версии 4 в истории нет | `./internal/infrastructure/storage/postgres/migration` · `TestFreshSchemaHasNoLegacySettlementRegister` | `migration.Run(scratchDatabase(t), withCrypto(t))` на новой пустой базе: `result.Schema.Version == version.ExpectedSchemaVersion == 10`; в текущей схеме (`relnamespace = current_schema()::regnamespace`) нет таблиц `LIKE 'reg\_settlement\_%'`, функций `update_settlement_balance_on_insert`, `update_settlement_balance_on_delete`, `recalculate_settlement_balance` (`pg_proc`, та же схема), пользовательских триггеров `LIKE 'trg\_settlement\_%'` (`NOT tgisinternal`); применённые версии `goose_db_version_platform` — ровно `[0,1,2,3,5,6,7,8,9,10]` |
| 2 | Пропуск версии 4 не ломает полный цикл миграций | `./internal/infrastructure/storage/postgres/migration` · `TestRunAllFreshCryptoLifecycleSchema` (существующий); `./internal/core/version` · `TestExpectedSchemaVersionMatchesPlatformMigrations`; `./db` · `TestEmbeddedMigrationsAreConsistent` | `DownTo(0)` всех историй и повторный `Up` проходят; `ExpectedSchemaVersion` равен максимальной версии платформенных миграций; встроенные миграции согласованы |
| 3 | Движок не имеет встроенных регистров и проводит только добавленные | `./internal/domain/posting` · `TestNewEngineHasNoBuiltInRegisters` (white-box, `package posting`) | после `NewEngine(nil)`: `len(e.visitors) == 0`, `len(e.recorders) == 0`; с фейковым регистром через `AddVisitor`/`AddRecorder` полный цикл `Post` → перепроведение → `Unpost`: visitor собирает движения в `Extensions`, `IsEmpty` ложно, recorder получает `RecordFromSet` и `ReverseMovements` с ожидаемыми версиями; без фейкового регистра набор пуст (`IsEmpty`) и recorders не вызываются |
| 4 | Маршруты документов собирают движок и провайдеры без старого регистра | `./internal/infrastructure/http/v1` · `TestDocumentRoutesBuildTheDefaultEngine` | `registerDocumentRoutes` с `cfg.PostingEngine == nil` и фиктивной `DocumentRegistration`, сохраняющей `deps`: `deps.PostingEngine != nil`; без модулей и регистров `len(deps.MovementProviders) == 0`; с `cfg.PostingModules` — ровно провайдеры модулей |
| 5 | Проведение, перепроведение и отмена документов конфигураций работают без старого регистра | `./configurations/trade/...`, `./configurations/automotive/...` (интеграционные, существующие) | все тесты зелёные, включая остатки расчётов, склада и себестоимости |
| 6 | `pkg/sdk` 4.0.0, все конфигурации объявляют 4.0.0, стек отвергает слой на 3.x | `./pkg/sdk` · `TestCompatible`; `./internal/architecture` · `TestSDKIsAFacade`; `./internal/configuration` · `TestAnAddOnRunsOnlyOnACompatibleBase` (новые случаи); проверки конфигураций (`sdktest.Check` в `trade`, `automotive`, `crypto`; `configurationtest.Check` в `none`) | `Compatible("4.0.0")` — да, `"3.14.0"` и `"4.1.0"` — нет; `CheckStack` отказывает базе с `APIVersion` `3.14.0` и надстройке с `3.14.0` при платформе 4.0.0; надстройка с `BaseVersion` `2.0.0` на базе `trade` 2.0.0 принимается, на базе 1.x — нет; каждая конфигурация проходит `CheckAPIVersion` |
| 7 | Платформа не объявляет регистров накопления | `./internal/architecture` · `TestPlatformMigrationsHaveNoAccumulationRegisters` | ни один `db/migrations/*.sql` не создаёт таблицу `reg_*_movements` или `reg_*_balances`; на текущем `HEAD` (с `00004`) тест падает |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/... ./internal/core/... ./internal/domain/posting/... ./internal/infrastructure/... ./internal/configuration/... ./pkg/sdk/... ./configurations/... ./db/...
golangci-lint run ./...
go run ./cmd/http-contracts -check
make check-configurations
```

Gates дополнительно запускают пакеты из файла `unit` задачи (критерии в пакетах, которые срез может не менять): `./db/... ./internal/core/version/... ./internal/configuration ./internal/configuration/none/...`.

Интеграционные тесты (файл `integration` задачи, один вызов `go test` на строку; gates дают тестам миграций пустую базу `METAPUS_TEST_MIGRATION_DSN` и `TENANT_POSTGRES_TEST_URL`; каждая строка обязана пройти хотя бы один тест):
```bash
-run ^Test(RunAll|FreshSchema|RunMoves|RunRefuses|PlatformPermission) ./internal/infrastructure/storage/postgres/migration/...
./configurations/trade/... ./configurations/automotive/...
```

## Документация
- `docs/sdk/CHANGELOG.md`: 4.0.0 «Удалено» — `posting.LineCounter`, члены `MovementSet`, `BaseAccumulationRepo.DeleteMovementsByRecorder`; все конфигурации обновлены; почему без `Deprecated` (до релиза).
- Правило до релиза и порядок перехода — `docs/sdk/README.md`, `docs/reference/development-rules.md`, `db/migrations/README.md`, скилл `metapus-architecture` (пункт 8 «Что входит»).
- `db/migrations/README.md`: таблица файлов без `00004` и с `00010`, пропуск версии объяснён.
- `docs/trade/README.md`: версия 2.0.0.
- `docs/METADATA.md`, `docs/systems/posting-engine.md`, `docs/howto/new-document.md`, `docs/reference/document-register-matrix.md`: без старого регистра; новый документ двигает декларативный регистр.
