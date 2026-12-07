# 017 — Блокировка справочника: загрузка из файла без взаимоблокировок

> План: замечание N1 ревью 015 (`remarks.jsonl`), продолжение исправления после 016 · Статус: agreed (раунд 1, `design-discussion.md`)

## Зачем
Загрузка справочника из файла (`auto_import.go`) пишет все строки в одной транзакции в порядке файла. Каждая строка берёт свои блокировки: строку справочника, ключи хуков конфигурации, уникальный индекс кода. Одиночная запись из формы берёт их в каноническом порядке, загрузка — в порядке файла. Отсюда взаимоблокировки (PostgreSQL `40P01`, ответ 500):
- **загрузка ↔ загрузка одного справочника.** Два файла обновляют одни элементы (`matchByCode`) или создают одинаковые новые коды в разном порядке;
- **загрузка ↔ запись из формы.** Это хуки, которые блокируют строки справочника, кроме своей: `price_type.BeforeSave` (`ClearMain`) и платформенный `currency` (`ClearBase`). Ключи, отсортированные внутри одной записи (исправление 016), не помогают: загрузка берёт их строка за строкой;
- **загрузка договоров ↔ загрузка или запись видов цен.** Хук договора держит `FOR SHARE` на строках видов цен из разных строк файла, а запись вида цен — `FOR UPDATE` своей строки и `ClearMain` по другим.

Точечные сортировки глобальный порядок не дают. Системное правило — как у управляемых блокировок 1С. У справочника одна блокировка уровня справочника: исключительная — для пакетной записи и для записи, которая трогает не только свою строку; разделяемая — для пакетного чтения чужого справочника с удержанием строк. Её берут **до** блокировок строк.

## Что входит
1. **Платформа: блокировка справочника.** Файл `internal/infrastructure/storage/postgres/catalog_repo/lock.go`:
   - `LockCatalog(ctx, def entity.Definition) error` (исключительная) и `LockCatalogShared(ctx, def entity.Definition) error` (разделяемая): `pg_advisory_xact_lock` / `pg_advisory_xact_lock_shared` с двумя ключами — класс `0x4d485952` (класс нынешней иерархии) и `$table::regclass::oid::int` (N1);
   - **иерархия на том же ключе** (N1): `BaseCatalogRepo.LockHierarchy` сохраняет свои проверки (`r.hierarchical`, транзакция, READ COMMITTED) и берёт `LockCatalog`. Запись иерархического справочника и его блокировка справочника — одна блокировка: повторный вход мгновенный, разных классов на одну таблицу нет;
   - проверки (N8): `def.Kind == entity.CatalogKind`, `def.Table != ""`, есть транзакция в контексте, уровень изоляции READ COMMITTED (снимок под REPEATABLE READ не увидит фиксаций держателя, которого ждали). Таблица разрешается через `::regclass` — отсутствие таблицы даёт ошибку, а не `NULL`;
   - `LockCatalogWithTimeout(ctx, def, timeout) error` (N5): исключительная с ограничением ожидания. Ставит `lock_timeout` только на эту команду (`set_config(..., true)`), но не ослабляет уже меньший ненулевой. Прежнее значение возвращает только при успехе: после `55P03` транзакция прервана (`25P02`), и возврат скрыл бы ошибку. `55P03` превращается в сигнальную ошибку `catalog_repo.ErrCatalogBusy` (проверяется через `errors.Is`). Сырой SQL `lock_timeout` — в слое хранилища, общий с `command_repository.go`, если это делается без смены его поведения;
   - факты PostgreSQL (опыт Lead, `design-discussion.md`): блокировка повторно входима; откат точки сохранения снимает блокировку, взятую внутри неё; повышение «разделяемая → исключительная» ждёт чужих читателей, а два повышения взаимоблокируются; ожидание сверх `lock_timeout` — `55P03`.
2. **Платформа: загрузка берёт исключительную блокировку своего справочника** первой командой транзакции — до цикла по строкам и вне точек сохранения строк (откат точки сохранения снял бы её). Так же при `dryRun`. Загрузки одного справочника выполняются по очереди. Ожидание — 10 с (`LockCatalogWithTimeout`), затем 409 `IMPORT_IN_PROGRESS`. Константа таймаута — переменная пакета, которую тест может уменьшить (`importLockTimeout`), без отдельной опции API. Цикл строк прерывается при `ctx.Err() != nil` и при ошибке БД `55P03`/`57014`, а не помечает остальные строки «не записана» (N5).
3. **Ошибка `IMPORT_IN_PROGRESS`** — в `internal/core/apperror/error.go`: `CodeImportInProgress`, `NewImportInProgress()` (409, нейтральный текст «Справочник сейчас занят другой операцией. Повторите загрузку позже»). Ошибка PostgreSQL не кладётся в `Err`, чтобы middleware не писал ожидаемый 409 как ERROR. Подробности (справочник, таймаут) — `logger.Warn` в загрузке (N5).
4. **SDK.** `pkg/sdk/postgres/catalog_repo`: обёртки `LockCatalog`, `LockCatalogShared`. `LockCatalogWithTimeout` и `ErrCatalogBusy` в SDK не выходят: их использует только загрузка платформы. `sdk.APIVersion` → `5.3.0`, `pkg/sdk/sdk_test.go`, `docs/sdk/CHANGELOG.md`, `docs/sdk/README.md`. `trade.APIVersion()` → `5.3.0`.
5. **Платформенная валюта** (N4): запись валюты (`currency.Service`: создание и изменение) первым делом берёт `LockCatalog(currency)`. Хук `ClearBase` трогает чужую строку, правило п. 8 распространяется и на платформу. Где брать — в репозитории валют (`CurrencyRepo`), через порт сервиса, как `ClearBase`.
6. **`trade`: виды цен** (N2, N3, N7). Мажорная версия базы — `4.0.0`.
   - Порт делится: `price_type.Reader` — `Get`, `Main`, `LockReads(ctx)` (для читателей); `price_type.Writer` — `LockWrites(ctx)`, `Lock`, `Referenced`, `ClearMain` (для `BeforeSave`). `LockMain`, `Currency`, `lockMains` и проверка 409 из исправления 016 удаляются. Ключ `trade_main_price_type:<валюта>` больше не используется.
   - `BeforeSave(writer Writer)` первым делом вызывает `LockWrites` (`LockCatalog(price_type)`) при **каждой** записи вида цен, затем `Lock(id)` (`FOR UPDATE`), проверку валюты, `ClearMain`.
   - `price_type_repo`: `Get` — `FOR SHARE` (как сейчас), `Main` — тоже `FOR SHARE` (N7). Сами они блокировку справочника не берут: одиночный заказ и установка цен держат не больше одной строки вида цен и её не трогают. Так нет конвоя заказов за ждущей записью вида цен и нет инверсии с `FOR SHARE` договора в хуках заказа (N3).
   - `LockReads` (`LockCatalogShared(price_type)`) вызывает только `contract_trade.BeforeWrite` — перед `Get`, когда вид цен указан. Хук договора работает и в загрузке договоров, которая держит строки видов цен из многих строк файла. С разделяемой блокировкой загрузка договоров и запись или загрузка видов цен выстраиваются в очередь.
   - Фейки `price_type.Reader` в тестах `customer_order`, `price_setting`, `contract_trade` и `price_type` меняются под новые порты.
7. **Версии.** `trade` `Version` — `4.0.0`, `APIVersion` — `5.3.0`. `automotive.BaseVersion()` — `4.0.0` (и комментарий в `configuration.go`). `automotive` `APIVersion` остаётся `5.0.0`. Тесты: `configurations/trade/content/configuration_test.go`, `configurations/automotive/content/configuration_test.go` (там проверяется версия API базы). `docs/trade/README.md`, `docs/automotive/README.md`.
8. **Документация правила** (`docs/systems/transactions.md`, раздел «Pessimistic Locking», **Resource Ordering**):
   - иерархия: блокировки справочников → ключи хуков в отсортированном порядке → строки;
   - запись, хук которой блокирует строки своего справочника кроме своей, берёт `LockCatalog` своего справочника первым. Загрузка берёт его сама;
   - хук, который при пакетной записи (загрузке своего справочника) держит строки **другого** справочника, берёт `LockCatalogShared` того справочника до `FOR SHARE`. Одиночные документы, держащие одну строку чужого справочника, — нет: разделяемая блокировка у частой записи ставит её в очередь за ждущей исключительной (конвой). `LockCatalogShared` — только для малых, редко меняемых справочников;
   - между справочниками ссылки односторонние (ссылающийся → целевой). При взаимных ссылках двух справочников с блокировками справочника — захват в порядке `def.Table` до строк. Сейчас таких пар нет;
   - транзакция, которая может писать справочник, берёт исключительную раньше разделяемой;
   - таблица занятых классов двухключевых рекомендательных блокировок: `0x4d485952` — справочник и иерархия; `DocLocker` — `crc32(docType)` (N8).

   `docs/systems/data-import.md`: загрузки одного справочника по очереди, `dryRun` тоже ждёт, 409 `IMPORT_IN_PROGRESS`. `docs/trade/README.md`: блокировка видов цен.

## Что не входит
- Загрузка документов из файла: её нет.
- Повтор транзакции при `40P01`.
- Предсуществующий порядок `lockMarked` (по имени сущности, затем id) против записи помеченного договора с помеченным видом цен (N9): удаление помеченных держит договор и ждёт вид цен, запись договора — наоборот. Срез это не меняет, записывается в журнал.
- Нумератор при загрузке с явным кодом против записи из формы с пустым кодом (N9): возможный редкий цикл на `sys_sequences` и уникальном коде у обычных справочников. Записывается в журнал.
- Демо-сид пишет `cat_price_types` прямым `INSERT` в своей транзакции без конкурентов — не затрагивается.

## Решения
- **Где.** Механизм — платформа (`catalog_repo`, правило 2 `metapus-architecture`: общий механизм — в платформу одной функцией), конфигурация получает его через `pkg/sdk`. Точка вызова в конфигурации — её репозиторий (`price_type_repo`), как `LockIntegrationConfiguration`.
- **Один ключ на таблицу** (N1). Иерархия уже берёт исключительную табличную блокировку при каждой записи иерархического справочника. Второй класс на ту же таблицу не даёт параллельности, но даёт AB-BA между загрузкой и записью из формы.
- **Отвергнуто:** (а) сортировать строки файла: меняется порядок кодов и номера строк в ошибках, ключи хуков не упорядочить; (б) хук «до загрузки» с двухфазным разбором: при одной блокировке справочника не нужен; (в) `pg_try_advisory_xact_lock` с немедленным 409: короткая запись из формы давала бы ложный отказ; (г) повтор при `40P01`: прячет ошибку порядка; (д) `SERIALIZABLE`: SSI даёт `40001` с повторами, а иерархия требует READ COMMITTED; (е) разделяемая блокировка видов цен у каждого читателя (черновик раунда 1): конвой заказов за ждущей записью вида цен и инверсия с `FOR SHARE` договора в хуках заказа (N3).

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции, существующие данные | не затрагивает: рекомендательные блокировки не хранятся в схеме, миграций нет |
| HTTP API, сгенерированные контракты фронта | новый код ошибки `IMPORT_IN_PROGRESS` (409) у `POST /catalog/<route>/import` и `.../import` с `dryRun`. Тела те же, `http-contracts` не меняются (ошибки — общий конверт) |
| Формы и списки фронта | не затрагивает: `catalog-import-dialog.tsx` показывает сообщение ошибки из конверта (проверено Neon) |
| Права: роли, FLS, RLS | не затрагивает: блокировка берётся после проверки прав маршрута. Отказ в правах блокировку не берёт |
| Фильтры, поиск, выгрузка XLSX | не затрагивает: чтение списка и `ExportList` не блокируют |
| Поиск ссылок и связанные документы | не затрагивает |
| Удаление помеченных | не меняется. Предсуществующий порядок `lockMarked` — в «Что не входит» |
| Загрузка XLSX | **основное изменение**: исключительная блокировка своего справочника первой; по очереди; `dryRun` тоже ждёт; цикл прерывается на таймаутах |
| Иерархия справочников | `LockHierarchy` — та же блокировка справочника. Поведение записи иерархических справочников не меняется: исключительная табличная блокировка была и есть |
| Нумератор | не меняется. Редкий предсуществующий цикл — в «Что не входит» |
| Проведение, регистры | не затрагивает: заказ и установка цен блокировку справочника не берут, держат одну строку вида цен `FOR SHARE` |
| Хуки, outbox, автоматизации, уведомления | `price_type.BeforeSave`, `contract_trade.BeforeWrite`, хуки `currency` меняют порядок блокировок (пп. 5–6). Outbox и уведомления не затрагиваются |
| Расширения и надстройки | `price_type.Reader` делится на `Reader` и `Writer` — мажорная `trade` `4.0.0`, `automotive.BaseVersion` `4.0.0`. Хуки расширений (`OnWrite`) выполняются в транзакции записи и подчиняются тому же правилу |
| Отчёты, печатные формы | не затрагивает |
| Транзакции и конкурентная запись | **основное изменение**: иерархия блокировок и реестр классов (п. 8). Оптимистическая версия не меняется |
| Идемпотентность | не затрагивает: `/import` без `CommandIdempotency`, повтор после 409 — новая загрузка |
| Наблюдаемость | 409 загрузки — `logger.Warn` со справочником и таймаутом, не ERROR |
| Многоарендность | ключ — oid таблицы в базе тенанта, базы не пересекаются |
| `pkg/sdk` | `LockCatalog`, `LockCatalogShared` — `5.3.0`, CHANGELOG, README |

## Файлы
| Файл | Что |
|---|---|
| `internal/infrastructure/storage/postgres/catalog_repo/lock.go` | новый: `LockCatalog`, `LockCatalogShared`, `LockCatalogWithTimeout`, `ErrCatalogBusy` |
| `internal/infrastructure/storage/postgres/catalog_repo/hierarchy.go` | изменить: `LockHierarchy` через `LockCatalog` |
| `internal/infrastructure/http/v1/auto_import.go` | изменить: блокировка первой, 409, прерывание цикла |
| `internal/core/apperror/error.go` | `CodeImportInProgress`, `NewImportInProgress` |
| `internal/domain/catalogs/currency/service.go`, `catalog_repo/currency.go` | блокировка справочника при записи валюты |
| `pkg/sdk/postgres/catalog_repo/catalog_repo.go`, `pkg/sdk/sdk.go`, `pkg/sdk/sdk_test.go`, `docs/sdk/*` | обёртки, 5.3.0 |
| `configurations/trade/domain/catalogs/price_type/model.go`, `model_test.go` | `Reader`/`Writer`, `BeforeSave` |
| `configurations/trade/infrastructure/storage/postgres/price_type_repo/repo.go` | `LockWrites`, `LockReads`, `FOR SHARE` в `Main` |
| `configurations/trade/domain/catalogs/contract_trade/model.go`, `model_test.go` | `LockReads` перед `Get` |
| `configurations/trade/content/register.go` | новые порты в регистрации |
| тесты и фейки `customer_order`, `price_setting` | новые порты |
| `configurations/trade/content/configuration.go`, `configuration_test.go` | `4.0.0`, `5.3.0` |
| `configurations/automotive/content/configuration.go`, `configuration_test.go` | `BaseVersion` `4.0.0`, версия API базы `5.3.0` в тесте |
| `configurations/trade/content/price_type_integration_test.go`, `contract_price_type_integration_test.go` | критерии 6–8 |
| `internal/infrastructure/storage/postgres/catalog_repo/lock_integration_test.go` | критерий 1 |
| `cmd/scaffold/import_lock_integration_test.go` (или рядом с `TestDeclaredCatalogLoadsItemsFromAFile`) | критерии 2–4 |
| `docs/systems/transactions.md`, `docs/systems/data-import.md`, `docs/trade/README.md`, `docs/automotive/README.md` | правило и поведение |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | Блокировка справочника: совместимость режимов, повторный вход, точки сохранения, проверки | `./internal/infrastructure/storage/postgres/catalog_repo` · `TestLockCatalog` (integration) | две сессии: shared+shared проходят; exclusive ждёт shared и exclusive (`pg_blocking_pids` + `pg_locks` с `classid`/`objid` = класс и oid таблицы); разные таблицы не мешают; повторный `LockCatalog`/`LockCatalogShared` в той же транзакции мгновенны. Взятая до `SAVEPOINT` переживает `ROLLBACK TO SAVEPOINT`, повторно взятая внутри — тоже, а взятая только внутри снимается. Ошибки: вне транзакции, под REPEATABLE READ, у документа и у `Definition` без таблицы. `LockHierarchy` и `LockCatalog` одной таблицы — один ключ: держатель одной блокирует другую |
| 2 | `LockCatalogWithTimeout`: ждёт не дольше заданного, возвращает `ErrCatalogBusy`, не ослабляет меньший `lock_timeout`, при успехе возвращает прежний | там же · `TestLockCatalogWithTimeout` | держатель в другой сессии: ошибка `ErrCatalogBusy` за ~таймаут. Без держателя: после вызова `current_setting('lock_timeout')` равен прежнему (`0` и ранее заданный `2s`). При заранее заданном `100ms` и таймауте `10s` ожидание обрывается по `100ms` |
| 3 | Две загрузки одного справочника, обновляющие одни элементы в обратном порядке, обе применяются; без блокировки справочника одна получает `40P01` | `./cmd/scaffold` · `TestImportsOfOneCatalogQueue` | загрузка 1 (`A`, `B`, `matchByCode`) останавливается тестовым триггером с затвором на строке `B` (после записи `A`). Загрузка 2 (`B`, `A`) ждёт рекомендательную блокировку: `writer1PID = ANY(pg_blocking_pids(pid))`, `wait_event = 'advisory'`, в `pg_locks` — oid таблицы. После отпускания обе `applied: true`, значения — второй загрузки. Опыт без п. 2 (overlay) — `40P01` в отчёте |
| 4 | Блокировка держится всю загрузку и при `dryRun`; таймаут даёт 409 без записи | `./cmd/scaffold` · `TestImportsOfOneCatalogQueue/{failed_row_keeps_lock,dry_run,busy}` | (а) первая строка файла с ошибкой (откат точки сохранения), загрузка на затворе: вторая загрузка всё равно ждёт рекомендательную; (б) загрузка с `dryRun: true` на затворе: обычная загрузка ждёт; (в) тест держит `LockCatalog` сам, `importLockTimeout` уменьшен до ~200 мс: ответ 409, код `IMPORT_IN_PROGRESS`, текст из п. 3, строк не добавилось, цикл строк не выполнялся |
| 5 | Запись вида цен берёт блокировку справочника первой при любом `IsMain`; договор берёт разделяемую до `Get` | `./configurations/trade/domain/catalogs/price_type` · `TestBeforeSave`; `./configurations/trade/domain/catalogs/contract_trade` · `TestBeforeWrite` | порядок вызовов фейка: `LockWrites` первый во всех случаях (основной, неосновной, помеченный, смена валюты); `ClearMain` — только у основного. У договора — `LockReads` перед `Get`, когда вид цен указан, и ни одного вызова при пустом |
| 6 | Встречный перенос основных видов цен не взаимоблокируется | `./configurations/trade/content` · `TestPriceTypeMainsSwapCurrencies` | сохранён из исправления 016 (вторая запись ждёт рекомендательную, обе без ошибок) |
| 7 | Загрузка видов цен с основными двух валют не взаимоблокируется с другой загрузкой, с записью из формы и с загрузкой договоров — в обоих направлениях | `./configurations/trade/content` · `TestPriceTypeImportsQueue` | подтесты с затвором, ожидание второго подтверждено `pg_blocking_pids` и `wait_event = 'advisory'`. (а) две загрузки видов цен: файлы с основными RUB→USD и USD→RUB — обе применяются, один основной на валюту. (б) PUT переноса основного против загрузки: PUT первый — оба 200; загрузка первая со сменой `version` нужной строки в `ClearMain` — PUT 409 `CONCURRENT_MODIFICATION` (не 500 и не `40P01`). (в) загрузка договоров со ссылками на виды цен против загрузки видов цен со сменой валюты, обе очерёдности: договоры первые — загрузка видов цен не применяется, ошибка строки `TRADE_PRICE_TYPE_CURRENCY_LOCKED`; виды цен первые — загрузка договоров проверяет новые валюты (`TRADE_PRICE_TYPE_CURRENCY_MISMATCH` у строк с другой валютой). Нигде нет `40P01` и 500 |
| 8 | Смена валюты вида цен ждёт фиксации договора, который его выбрал, на блокировке справочника; пометка удаления ждёт `FOR SHARE` из `Get` | `./configurations/trade/content` · `TestContractPriceTypeLocksCurrency/currency_update_waits_for_contract_commit`, `.../deletion_mark_waits_for_contract_commit` | (а) PUT ждёт рекомендательную блокировку справочника видов цен (`wait_event = 'advisory'`, `pg_locks` с oid `cat_price_types`), которую держит транзакция POST договора. После фиксации — 422 `TRADE_PRICE_TYPE_CURRENCY_LOCKED`. Без `LockReads` (overlay) проверка рекомендательного ожидания падает — опыт в отчёте. (б) `POST .../deletion-mark` вида цен ждёт строку (`FOR SHARE` договора), после фиксации договора — 200 |
| 9 | Запись валюты платформы под блокировкой справочника | `./cmd/scaffold` или пакет валюты · `TestCurrencyWritesLockTheCatalog` (integration) | PUT валюты с `isBase` ждёт рекомендательную блокировку, которую держит тест (`LockCatalog(currency)`), и проходит после отпускания. Загрузка валют против PUT переноса базовой — без `40P01` |
| 10 | Версии и границы | `./pkg/sdk` · `TestCompatible`; `./internal/architecture` · `TestSDKIsAFacade`; `./configurations/trade/content` · `TestTradeKeepsTheConfigurationContract`; `./configurations/automotive/content` · `TestAutomotiveKeepsTheConfigurationContract` | SDK 5.3.0; `trade` 4.0.0 и 5.3.0; `automotive` `BaseVersion` 4.0.0 совместима, API 5.0.0 |
| 11 | Прежние тесты видов цен, договоров, заказов, иерархии и загрузки проходят | gates (`integration`) | `TestPriceType*`, `TestContractPriceType*`, `TestOrderLinesTakeThePriceList`, `TestDeclaredCatalogLoadsItemsFromAFile`, тесты иерархии `cmd/scaffold` |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/...
go test -short ./configurations/... ./pkg/sdk/... ./internal/infrastructure/storage/postgres/catalog_repo/... ./internal/infrastructure/http/v1/... ./internal/domain/catalogs/currency/...
golangci-lint run ./...
go run ./cmd/http-contracts -check
```

Интеграционные (файл `integration`):
```bash
METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable \
  go test -tags integration -p=1 -count=1 -v <аргументы из integration>
```

## Документация
- `docs/systems/transactions.md` — п. 8.
- `docs/systems/data-import.md` — очередь загрузок, `dryRun`, 409, файловая карта.
- `docs/trade/README.md`, `docs/automotive/README.md` — версии 4.0.0, блокировка видов цен.
- `docs/sdk/CHANGELOG.md`, `docs/sdk/README.md` — 5.3.0.
