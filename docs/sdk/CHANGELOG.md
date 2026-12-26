# CHANGELOG публичного API (`pkg/sdk`)

Каждое изменение `pkg/sdk` записывается здесь вместе с новой `sdk.APIVersion` ([правила](README.md#версионирование)).

## 20.1.0 — 2026-12-26

- `registerreport.Combined` объявляет [отчёт по нескольким регистрам](../systems/reporting-system.md#отчёт-по-нескольким-регистрам): текущие остатки рядом по общим измерениям и суммы, вычисленные из них. Строки собирает исполнитель набора, а права, ограничения записей и свёртку берёт на себя платформа.
- `readpolicy.RegisterQuery` — что исполнитель читает из регистра через `ReadConstraints.RegisterSource`.

## 20.0.0 — 2026-12-26

- **Несовместимо:** `printing.PrintTable.Columns` — теперь `[]printing.PrintColumn`, а не `[]string`. У колонки есть заголовок `Label` и признак `Number`: числа прижаты вправо, текст остаётся слева ([колонки](../systems/printing-system.md#колонки-таблицы)). Раньше вправо уходило всё, кроме первой колонки, а в DOCX числа не выравнивались.
- **Несовместимо:** в [своём шаблоне тенанта](../systems/printing-system.md#7-свой-шаблон-тенанта) заголовок колонки — `.Label`: `{{range .Table.Columns}}{{.Label}}{{end}}`. Классы `num`, `qty`, `money` и `center` в стилях платформы заменены одним `number`.
- `printing.HorizontalSignatures` печатает под линией «подпись / ФИО» вместо английского текста.

## 19.5.0 — 2026-12-26

- `AutoDocument.FillPart(part, label, fill)` добавляет над табличной частью [кнопку заполнения](../systems/extension-api.md). Сервер строит строки по шапке несохранённого документа. В метаданных части — `fillLabel`.
- Расчётное поле-указатель (`*types.Quantity` с `meta:"calc:…"`) остаётся пустым, пока пуст операнд-указатель. В метаданных необязательное число отмечено `blank`.

## 19.4.0 — 2026-12-26

- `registry.OptionCanDisable(check)` — проверка перед [выключением опции](../systems/configuration-layers.md#проверка-перед-выключением-и-чтение-опции-в-проведении). Её ошибка оставляет опцию включённой.
- `registry.HoldOption(reg, opt)` возвращает функцию, которая читает опцию и удерживает её значение до конца транзакции. Нужна проверкам проведения, верным только при включённой опции.
- `accumulation.Definition.Option` привязывает к опции регистр целиком. При выключенной опции движения пишутся как обычно, а записи регистра, его отчёты и движения документа не показываются.
- Тег `meta:"ownedBy:<поле шапки>"` у ссылки на [подчинённый справочник](../systems/subordinate-catalogs.md#ссылка-в-пределах-владельца) ограничивает выбор элементами владельца из этого поля.
- Во фронтенде у `NavSectionItem` и `CommandNavItem` появилось поле `option`: пункт меню и команда видны только при включённой опции.
- `sdktest.CheckFilters` проверяет отборы при всех включённых опциях.

## 19.3.0 — 2026-12-26

- Тег `meta:"copy:false"` работает и у табличной части: её строки не переносятся в копию. Так помечают расшифровку, которая относится только к исходному документу.
- `accumulation.Register.Present` называет объекты с правами читателя. Нужен для сообщений собственного контроля регистра (`Control`).
- `AppError.WithObjects` передаёт объекты, которые названы в тексте ошибки. Форма показывает их имена ссылками.
- `domain.RefResolveResult` — представление объекта, метод `URL` даёт адрес его карточки.

## 19.2.0 — 2026-12-26

- Документ из `registry.Document`, кроме `ReadOnly()`, [можно скопировать](../systems/extension-api.md#2-регистрация-новых-сущностей) из списка: кнопкой, F9 или из меню строки. Включать ничего не нужно. Документ с ручной регистрацией объявляет `Copy: true`.
- Тег `meta:"copy:false"` не переносит реквизит или колонку в копию. Отметьте им состояния и связи, которые относятся только к исходному объекту.
- Маршрут `POST /:id/copy` у документов удалён: его не было ни у одного документа, а форма им не пользовалась.

## 19.1.0 — 2026-12-25

- У ссылок на справочники с группами есть отборы «В группе» и «Не в группе» ([правила](../systems/filtering.md#отбор-по-группе)): в списках, регистрах и отчётах, в шапке, в строках и за ссылками. Объявлять ничего не нужно. В метаданных такое поле отмечено `refHierarchy`.
- Операторы `filter.InHierarchy` и `filter.NotInHierarchy` проверяют названное поле. Раньше они искали по самой записи списка, какое бы поле ни назвал запрос. Поэтому `parent_id in_hierarchy` больше не возвращает саму группу. Значение должно быть ID, а справочник — иерархическим, иначе ответ `400`.
- `postgres.FilterConditions` поддерживает отбор по группе, `sdktest.CheckFilters` его проверяет.
- В отчётах родитель и группа за ссылкой раскрываются до своих реквизитов, как в списках: «Контрагент → Родитель → Наименование».

## 19.0.0 — 2026-12-25

- Правка справочника или документа из `registry.Catalog` и `registry.Document` хранит в журнале событий [прежние и новые значения](../systems/infrastructure-layer.md#история-изменений-объекта). Настраивать ничего не нужно.
- Эти значения показывает [кнопка «История»](../systems/change-history.md) в форме и отдаёт `GET …/:id/history`, с правами на объект, его поля и ссылки. История статусов документа стала вкладкой в том же окне.
- **Несовместимо:** `domain.NewEventLogCatalogService` и `domain.WithEventLog` удалены. Сервис с ручной регистрацией пишет журнал после `service.RecordEvents(deps.EventWriter, nil)`: событие сохраняется в транзакции записи, ошибка журнала её откатывает. Неудачные команды документов добавляет `domain.WithFailureLog`.
- **Несовместимо:** пометка документа на удаление и её снятие пишут `document.set_deletion_mark` и `document.clear_deletion_mark`. Раньше оба действия записывались как `document.delete`.
- `catalog_repo.ClearFlag` снимает признак «Основной» с остальных элементов, поднимает их версию и пишет их историю.
- Все конфигурации объявляют SDK 19.0.0.

## 18.0.0 — 2026-12-24

- **Несовместимо:** `Registry.RegisterRegister` принимает только регистр с описанием: имя, право, запись, таблица, представление и вид (`metadata.KindAccumulation` или `KindInformation`) ([правило](../systems/extension-api.md#3-точки-расширения)). Без описания сборка не проходит. Из него берутся метаданные, право `register:<ключ>:read` и строка в редакторе профилей безопасности.
- «Курсы валют» — объект метаданных `exchange_rate`. Право на их чтение и его выдача ролям объявлены в коде, а не в миграции `00002`. Существующие базы это не меняет.
- Маршруты `/registers/exchange-rates` применяют профиль безопасности: скрытых полей в котировке нет, запрещённые записи не возвращаются ([правила](../systems/exchange-rates.md#права)).
- **Несовместимо:** регистры сведений описаны в метаданных. Поле записи с тегом `register` требует тега `json`, иначе сборка не запустится. Ключ регистра не должен совпадать с ключом другого объекта.
- **Несовместимо:** у регистра сведений есть право на чтение: своё `register:<ключ>:read` или право объекта, названного в новом поле `information.Definition.ReadWith` ([как выбрать](../systems/auth-security.md#регистры-сведений)). Без него записей нет на вкладке «Движения» документа. Выдайте право ролям, которые должны их видеть.
- `readaccess.ReadableRecords` оставляет из записей регистра сведений те, что пользователь может видеть.
- В метаданных регистра есть его вид `registerKind`. По нему матрица доступа, редактор роли и профиль безопасности делят регистры на накопления и сведений.
- У каждого регистра из метаданных есть [экран записей](../systems/posting-engine.md#просмотр-и-правка-записей): «Администрирование → Регистры».
- `information.Definition.Editable` разрешает править записи независимого регистра вручную и вводит право `register:<ключ>:update`. По умолчанию правки нет.
- **Несовместимо:** `migration.AccumulationDDL` печатает индекс `idx_<таблица движений>_period (period, line_id)` для каждого регистра накопления. Добавьте его в миграции своих регистров и пересоздайте базы разработчиков.
- Отбор по реквизитам ссылки (`counterparty_id.inn`) работает в каждом списке и регистре без объявления ([правила](../systems/filtering.md#отбор-по-реквизитам-ссылки)). **Несовместимо:** удалены `RegisterReferenceField` репозиториев и `PartStore.RegisterFilters`. `NewDocumentRepoForDefinition` сам подключает отборы по строкам и требует, чтобы в модели было поле каждой табличной части из `Definition`.
- Отбор проходит до трёх ссылок подряд (`contract_id.counterparty_id.parent_id.name`). Предел `metadata.MaxReferencePath` общий для списков, регистров и отчётов: раньше списки проходили одну ссылку.
- Отчёт отбирает по реквизитам надстройки за ссылкой и по суммам за ней. В дереве полей отчёта за ссылкой те же реквизиты, что в отборах списков: добавились родитель, группа и пометка удаления. Того, что пользователю запрещено читать, в нём нет.
- `schema.TypeRef` объявляет ссылку в наборе данных отчёта. `sdktest.CheckFilters` проверяет и отборы отчётов.
- `.References(...)` справочника дополняет его ключ. Раньше перечисленные имена заменяли его, и ссылка по ключу не находила справочник.
- `postgres.FilterConditions` даёт условия отбора списку, запрос которого конфигурация пишет сама.
- `sdktest.CheckFilters` проверяет, что сервер выполняет каждый отбор, который предлагает панель. `sdktest.EntityRoutes` подключает маршруты объектов и регистров.
- Тег `meta:"total:false"` [исключает число из итогов](../systems/extension-api.md#2-регистрация-новых-сущностей): код строки больше не складывается в «Итого».
- `registry.Presentation.GenitivePlural` и `Description` [поясняют пустой список](../systems/extension-api.md#2-регистрация-новых-сущностей): чего в нём нет, что это за объекты и зачем они. Без них список показывает только «Здесь пока нет записей».
- Все конфигурации объявляют SDK 18.0.0.

## 17.1.0 — 2026-12-25

- У каждого документа из `registry.Document`, кроме `ReadOnly()`, есть [«Связанные документы»](../systems/related-documents.md): кнопка на форме и маршрут `/:id/related-documents`. Добавьте в свои миграции индекс `(basis_type, basis_id)` для таблиц с основанием. Для тестов есть `sdktest.NewRelatedDocRepo`.
- `AutoDocument.PickColumns` и `registry.NewPickColumns` добавляют в [«Каталог» и «Подбор» табличной части](../systems/extension-api.md) колонки документа, например остаток и цену. Черновик и позиции приходят в `registry.PickQuery`, ответ — `registry.PickAnswer`.
- `AutoDocument.ListViews` поставляет вместе с конфигурацией [готовые виды списка](../systems/extension-api.md#2-регистрация-новых-сущностей): `registry.ListView` с ключом, именем и условиями `registry.ListViewFilter`. Их выбирают кнопкой рядом с «Создать».
- Все конфигурации объявляют SDK 17.1.0.

## 17.0.0 — 2026-12-23

- **Несовместимо:** `DocumentService.PostAndSave` заменён на `CreateAndPost`, который принимает только новый документ. Для записанного он возвращает `409`: изменить и провести такой документ можно через `UpdateAndRepost`, провести без изменений — через `Post`. Поэтому `BeforeCreate` всегда выполняется для нового документа, и проверять в нём версию или искать запись в базе больше не нужно ([жизненный цикл](../systems/crud-pipeline.md#5-единый-lifecycle-документов)).
- Нарушение любого уникального индекса справочника возвращается как `409` с именем поля ([правило](../systems/crud-pipeline.md#4-generic-repository)). Раньше так было только с кодом. Своя обёртка репозитория для этого не нужна.
- Все конфигурации объявляют SDK 17.0.0.

## 16.1.0 — 2026-12-23

- Тег `meta:"clearOn:<колонка>|<колонка>"` [очищает редактируемую колонку](../systems/extension-api.md#2-регистрация-новых-сущностей) табличной части в форме, когда пользователь меняет одну из названных.

## 16.0.0 — 2026-12-23

Из схемы и публичного API убраны служебные столбцы и функции, которыми никто не пользовался.

- **Несовместимо:** у таблиц нет столбца `_txid`, у `entity.CDCFields` — поля `TxID`, у миграций — функции `update_txid_column()`. Уберите столбец и его триггер из своих миграций. Базы разработчиков нужно пересоздать.
- **Несовместимо:** у таблиц нет столбца `_deleted_at`, у `entity.BaseEntity` — встроенных `entity.CDCFields`, у миграций — функции `soft_delete_with_timestamp()`. Живой объект — `NOT deletion_mark`: замените условия `_deleted_at IS NULL`, в том числе в частичных индексах и `ON CONFLICT`. У `readaccess.Definition` нет поля `SoftDelete`: помеченные строки скрывает `HasDeletionMark`.
- Клиентские расширения (`extensions/`) и шаблоны `cmd/scaffold` импортируют платформу только из `pkg/sdk`. `extensions.Register` принимает `*registry.Registry`: это прежний тип под публичным именем.
- **Несовместимо:** функции, которые нужны только тестам, переехали в `sdktest`. Контекст с менеджером транзакций даёт `sdktest/txtest`: `WithTxManager`, `MustGetTxManager`, `WithCommitScope`, пакет не тянет адаптеры и годится для тестов домена. С новыми именами: `readaccess.New` → `NewReadService`, `readaccess.WithService` → `WithReadService`, `metadata.Inspect` → `InspectMetadata`, `metadata.NewRegistry` → `NewMetadataRegistry`, `jsoncodec.Marshal` → `MarshalResponse`, `contracts.Registry` и `Routes` → `HTTPContracts` и `HTTPRoutes`, `providerpolicy.Acquire` → `AcquireProvider`.
- С прежними именами в `sdktest`: `Compose`, `Assemble`, `Permissions`, `HTTPContractBundles`, `ErrorHandler`, `RegisterCatalogRoutes`, `RegisterDocumentRoutes`, `RegisterProcessingRoutes`, `BuildReadRegistry`, `NewAuthorizedReadService`, `NewMarkedObjectsRepo`, `NewRefFinderRepo`, `NewRefResolverRepo`, `NewCompiler`, `NewPolicyEngine`, `WithFieldPolicies`, `WithPolicyRules`, `ProjectForRead`, `BuildSecurityContext`, `NewAccountService`, `IsBulk`, `RetryAfter`, `ConfigureTracing`.
- **Несовместимо:** удалены `postgres.NewOperationQueue`, `postgres.NewTemporaryFiles`, пакет `tempfile` и описание очереди в `operation`. Фоновую работу и файлы объявляет [обработка](../METADATA.md#обработки); для её команд в `operation` остались `Run`, `Progress`, `RowError`, `RowErrors` и `Mode`.
- **Несовместимо:** удалено закрепление курсора за аккаунтом интеграции: `profiles.CursorPin` и поле `Profile.CursorPin`. Им никто не пользовался.
- **Несовместимо:** удалены типы и константы без потребителей: `domain.LookupService` и `DeletionMarkPreLocker`, `postgres.ErrTenantDatabaseUnavailable` и `BackoffStrategy`, `posting.StoredState` и `StateReader`, `readaccess.SearchTarget`, `printing.PrintSignatureBlock` и `MaxLabels`.

## 15.0.0 — 2026-12-23

Из платформы убраны механизмы, которые дублировали друг друга или ни на что не влияли.

- **Несовместимо:** у `tenant.Tenant` нет полей `Plan` и `Settings`, у `tenant create` — параметра `--plan`, у `<конфигурация>-seed` — переменной `TENANT_PLAN`: тариф и настройки тенанта никто не читал.
- `tenant history <uuid>` показывает, что и кто делал с тенантом. Имя берётся из `TENANT_OPERATOR` или из системного пользователя.
- Изменена миграция мета-базы `00001`, поэтому мета-базы разработчиков нужно пересоздать.

## 14.0.0 — 2026-12-23

Из публичного API убрано то, чем никто не пользовался или что ни на что не влияло.

- **Несовместимо:** у репозитория и сервиса справочника больше нет `GetPath` и `Exists`. Ветку читает `GetTree`, запись — `GetByID`.
- **Несовместимо:** у `HookRegistry` нет хуков после коммита: `OnAfterCreate`, `OnAfterUpdate`, `OnAfterDelete`, `Has` и констант `After*`. Последствие вне базы ставится в outbox из хука `OnTransaction*` ([порядок](../systems/crud-pipeline.md)).
- **Несовместимо:** удалены методы `PolicyEngine.InvalidateAllCache`, `Catalog.IsRoot`, `Contract.IsActive`, `Counterparty.IsCustomer` и `IsSupplier`, `Currency.Format`, `ToMinorUnits` и `FromMinorUnits`.
- **Несовместимо:** у `printing.PrintData` нет поля `Doc`: все форматы печати строятся по `Table`.
- **Несовместимо:** у организации нет полей `LogoURL`, `TaxSystem` и `FiscalYearStart`, у валюты и `demoseed.Currency` — `MinorMultiplier`: точность задаёт `DecimalPlaces`.
- **Несовместимо:** правила и аккаунты автоматизации не хранят организацию, у расписания нет `catch_up_policy`: после простоя правило запускается один раз.
- **Несовместимо:** поле `id.ID` или `*id.ID` модели, строки или параметров требует `meta:"ref:<ключ>"`, а технический идентификатор, в том числе `LineID` строки, — `meta:"type:id"`. Имя поля больше не определяет, куда ведёт ссылка: без тега сборка приложения остановится и назовёт поле ([правило](../howto/new-entity.md#ссылочные-поля-meta-ref-теги)).
- **Несовместимо:** контекст без `security.DataScope` не открывает записей: `CatalogService`, `BaseDocumentService` и сервис чтения возвращают `FORBIDDEN`, раньше были видны все. `security.NewDataScopeFromContext` удалён. HTTP, воркер и `postgres.ConnectTenant` задают права сами, [остальной код](../systems/auth-security.md#rls-row-level-security) — через `security.WithDataScope` или новый `security.WithSystemScope`.
- `security.DataScope` открыт как тип: конфигурация ограничивает записи маршрутов со своей политикой.
- **Несовместимо:** у `metadata.EntityActionDef` нет `RequiresSystemAdmin` и `Confirmation`, у `EntityActionUI` — `ToolbarMenu`: ни одно действие их не задавало. Кто может выполнить действие, решает `Permission`.
- **Несовместимо:** `importing.OpenTemporary` принимает источник третьим аргументом. Фоновая команда передаёт `run.File`.
- **Несовместимо:** [загрузка регистров сведений из файла](../systems/data-import.md#регистры-сведений-из-файла) стала обработкой `load_register`. Маршруты `/register-imports` и `/registers/information` и страница `/registers/imports` удалены. Кроме `register:<key>:import` пользователю нужно право `processing:load_register:run`: добавьте его ролям, которые загружают регистры.
- Итог и журнал фонового запуска обработки называют файл: `fileName` и `fileSize`.
- Событие `processing.finished` содержит ключ очереди `queue`.
- `operation.RowErrors` принимает общее число ошибок `Count` и свой текст `Message`, `operation.State` — имя и размер файла.
- Типы полей регистров накопления и сведений стали общими: `accumulation.FieldType` и `information.FieldType` — один тип. Вместо `FieldType.SQLType` — `Field.PhysicalColumns`.
- Изменены миграции `00003`, `00004` и `00011`, поэтому базы разработчиков нужно пересоздать.
- Все конфигурации объявляют SDK 14.0.0.

## 13.2.0 — 2026-12-23

- Обработка принимает [файл](../METADATA.md#файл-в-параметрах): поле `id.ID` с тегом `meta:"type:file"`. Файл передаётся частями через `POST /processings/:key/files`, фоновая команда получает его в `run.File`. После запуска файл остаётся у автора.
- Новый пакет `importing` читает такой файл как таблицу: `OpenTemporary` — построчно, `SampleTemporary` — заголовок и первые строки.
- `processing.Command.Validate` проверяет параметры одной команды после общего `Validate`.
- `information.Register.Load` и `Replace` записывают много записей независимого регистра в транзакции вызывающего кода. `Replace` ещё удаляет записи области, которых нет среди переданных ([описание](../systems/data-import.md#массовая-запись-из-кода)).
- `AutoDocument.ReadOnly()` оставляет документу список, форму и выгрузку: записывает его сама конфигурация.
- `AutoCatalog.ServiceFor(ctx)` и `AutoDocument.ServiceFor(ctx)` дают обработке сервис зарегистрированного объекта с его хуками, политиками и журналом событий. У документа — только при `ReadOnly()`.
- `sdktest.RunProcessing` выполняет в тесте одно задание обработки так же, как воркер.
- Во фронтенде `registerProcessingForm` принимает третьим аргументом экран итога задания, а `components/shared/file-input` передаёт файл.
- DTO передачи файлов получили общие имена: `CreateFileRequest`, `FileUploadResponse`, `PutFileChunkRequest`. Маршруты и поля прежние.
- «Торговля» и «Автозапчасти» собраны для SDK 13.2.0. Крипто осталось на 13.0.0.

## 13.1.0 — 2026-12-23

- `registry.Catalog(…).MassEdit(поля…)` и `registry.Extend(…).MassEdit(поля…)` открывают реквизиты справочника для [группового изменения](../METADATA.md#групповое-изменение-справочников). Код, наименование, владелец, признак группы, поля только для чтения, секреты и составные ссылки открыть нельзя: сборка приложения остановится.
- Если в сборке открыт хотя бы один реквизит, платформа регистрирует обработку `change_catalog` и право `processing:change_catalog:run`.
- В метаданных поля появился признак `massEdit`.
- `GET …/jobs/:id/parameters` возвращает параметры фонового запуска обработки его автору и администратору.
- «Торговля» и «Автозапчасти» собраны для SDK 13.1.0. Крипто осталось на 13.0.0.

## 13.0.0 — 2026-12-22

Календарная дата стала отдельным типом, а границы дня, месяца и года идут по [часовому поясу клиента](../systems/settings-system.md#часовой-пояс).

- `types.Date` — календарный день: `"2026-12-31"` в JSON, `DATE` в базе ([правила](../METADATA.md#даты-и-моменты)). Момент времени с этим типом отклоняется. Поле `time.Time` метаданные теперь называют `datetime`, а `date` — только `types.Date`.
- **Несовместимо:** `entity.SequencePeriod` получает пояс клиента: `SequencePeriod(loc *time.Location)`. Прежняя сигнатура без аргумента не считается закрывающим документом.
- **Несовместимо:** `contract.Contract.ValidFrom` и `ValidTo` стали `*types.Date`, `IsActive` принимает `types.Date`.
- **Несовместимо:** `Document.IsBackdated` удалён, им никто не пользовался.
- `Register.Location(ctx)` у регистров накопления и сведений возвращает пояс клиента. Домен берёт его здесь и не обращается к настройкам.
- Регистр сведений с периодичностью `Day` приводит период к началу дня клиента, а не дня UTC.
- Год в номере документа берётся в поясе клиента.
- [Реквизиты движения](../systems/posting-engine.md#измерения-и-реквизиты): поле с `register:"attribute"` хранится у движения и не делит остаток. Вид операции или основание больше не нужно делать измерением.
- Измерением, реквизитом и полем регистра сведений может быть `types.Date`.
- **Несовместимо:** измерения регистров накопления и сведений обязательны. Проведение и `Set` отклоняют движение или запись с пустым измерением, если оно не объявлено как `register:"dimension,optional"` и не связано с функциональной опцией. Необязательной бывает и составная ссылка. «Торговля» так объявила заказ в «Запасах» и договор в расчётах.
- **Несовместимо:** отчёт получает пустое необязательное измерение как `NULL`, а не как нулевой UUID.
- Перечисления показываются по подписи в движениях документа, отчётах и выгрузке.
- Загрузка регистра сведений из файла принимает даты.
- `entity.SequenceRule.By` делит [последовательность документов](../systems/document-sequences.md) по ссылке шапки, например по организации: у каждой своя граница. Столбец добавлен в миграцию `00008`.
- **Несовместимо:** валюта учёта одна у клиента, её читает `catalog_repo.AccountingCurrency`. Поле `organization.Organization.BaseCurrencyID` удалено, `organization.NewOrganization` принимает только код и название. Колонка убрана из миграции `00003`, поэтому базы разработчиков нужно пересоздать.
- Теги `meta:"recalc:<формула>"` и `recalcOn` [пересчитывают редактируемую колонку](../systems/extension-api.md#2-регистрация-новых-сущностей) табличной части в форме, когда пользователь меняет другую.
- `registry.DeclareRole` объявляет [роль конфигурации](../systems/auth-security.md#роли-конфигурации) или добавляет права готовой роли (`RoleAccountant`, `RoleManager`, `RoleUser`). Миграция тенанта приводит роли в соответствие с объявлением. Колонка `auth_role_permissions.declared` добавлена в миграцию `00002`.
- `settings.NewGroup` и `Registry.RegisterSettings` объявляют [настройки конфигурации](../systems/settings-system.md#настройки-конфигурации): хранение, форма, проверка ссылок и событие в журнале приходят от платформы. Таблица `sys_configuration_settings` добавлена в миграцию `00004`.
- Удаление помеченных объектов и поиск ссылок учитывают настройки. В своих тестах передайте их через `MarkedObjectsRepo.WithSettings(reg.SettingsGroups()...)`.
- Все конфигурации объявляют SDK 13.0.0.

## 12.4.0 — 2026-12-22

- `processing.Result.Page` — готовая страница, которую форма обработки показывает и печатает.
- Команда обработки может состоять из одного `Preview`: она ничего не меняет и не хранит, режим в метаданных — `view`.
- `printing.Labels`, `Label`, `LabelFormat`, `LabelRoll`, `LabelSheet`, `MaxLabels` и `render.Labels` — [этикетки и ценники](../systems/printing-system.md#этикетки-и-ценники).
- `v1.RegisterProcessingRoutes` подключает маршруты обработок, например в тестах конфигурации.

## 12.3.1 — 2026-12-22

- Ошибка в параметре [обработки](../METADATA.md#обработки) называет поле, таблицу и строку.
- Повтор запуска операции или обработки с тем же ключом получает `IDEMPOTENCY_IN_PROGRESS` или `IDEMPOTENCY_KEY_REUSED` вместо общего конфликта. По первому коду клиент сохраняет ключ и не запускает команду второй раз.

## 12.3.0 — 2026-12-22

- `workerjob.Protect` выполняет фоновую работу и превращает её панику в ошибку, стек пишет в лог. Он нужен горутинам, которые компонент воркера запускает сам ([паника в компоненте](../operations/worker-reliability.md#паника-в-компоненте)).
- `workerjob.Supervise` перезапускает компонент после паники, `workerjob.WithLease` возвращает панику обработчика как его ошибку, а панику продления — как `ErrLeaseLost`. Раньше паника останавливала весь процесс воркера.

## 12.2.2 — 2026-12-22

- Паника в исполнителе [операции](../systems/transactions.md#фоновые-операции) или фоновой команде обработки завершает только этот запуск с кодом `INTERNAL_ERROR`. Раньше она останавливала весь процесс воркера.

## 12.2.1 — 2026-12-22

- Очередь операций сама повторяет попытку после [временного сбоя базы](../systems/transactions.md#фоновые-операции): взаимной блокировки, конфликта сериализации, `lock_timeout` или потери соединения. Раньше такой сбой сразу завершал операцию, если исполнитель не вернул `operation.ErrInterrupted`. Исполнитель режима `External` в этом случае вызывается повторно с тем же `run.ID`.

## 12.2.0 — 2026-12-22

- `processing.Command.QueueKey` делит фоновые запуски команды на [очереди](../METADATA.md#обработки): запуски с одним ключом идут друг за другом, с разными — параллельно. Без него у команды одна очередь на тенант.
- `operation.Run.Report` записывает ошибки отдельных объектов и не прерывает операцию. Журнал сохраняется при любом исходе, счётчик ошибок растёт сам.
- Счётчики `Advance` и ошибки `Report`, переданные внутри `CommitBatch`, фиксируются вместе с пакетом. После сбоя операция продолжает с них, а не с нуля.
- `operation.State.CancelledBy` называет пользователя, отменившего операцию. Администратор видит и отменяет операции всех авторов.
- Завершение фоновой команды обработки попадает в журнал событий (`processing.finished`), автор получает уведомление. Столбцы добавлены в миграцию `00011`, поэтому базы разработчиков нужно пересоздать.

## 12.1.0 — 2026-12-22

- `accumulation.Definition.MonthlyTotals` включает [месячные итоги](../systems/posting-engine.md#месячные-итоги-исторических-остатков) регистра остатков: остаток на дату считается от начала месяца, а не по всей истории. Таблицы итогов создаёт миграция владельца регистра (их печатает `migration.AccumulationDDL`), строит воркер платформы. В тесте следующую контрольную точку строит `sdktest.AdvanceMonthlyTotals`. «Торговля» 6.3.0 ведёт их для регистра запасов и объявляет SDK 12.1.0.
- `posting.StoredState` и `posting.StateReader` позволяют стандартному репозиторию читать состояние проведения под блокировкой без табличных частей.
- `readaccess.SearchTarget` и `Service.SearchEntities` позволяют передать зарегистрированные цели поиска с колонками условия и представления. `Query.ResponseColumns` задаёт узкую проекцию, отдельную от входов политик. Первые страницы доступных целей отправляются пакетами, лимит применяется к каждой сущности после авторизации.
- Через `domain.LookupFrom` декоратор документа передаёт запрос подсказок в стандартный сервис. В SDK доступны `LookupService`, `LookupFields` и `LookupPage`. Крипто использует его в декораторе инвойсов.
- `domain.ListFilter.CountOnly` запрашивает итог без страницы. При недоступном точном итоге `TotalCount` равен `nil`. Обёртки репозиториев пропускают обогащение строк в этом режиме. Крипто так считает кошельки без загрузки дополнительных данных и объявляет SDK 12.1.0.

## 12.0.0 — 2026-12-22

Удалены части SDK, которыми не пользуется ни одна конфигурация.

- `registers.AccumulationStore`, `registers.InformationStore` и их конструкторы удалены. Декларативные регистры привязывает к хранилищу реестр.
- `accumulation.Install` и `information.Install` удалены. Движок воркера или теста собирает `v1.InstallRegisters` из реестра.
- `registerreport.Source`, `Fields` и `Filters` удалены. Набор данных по регистру объявляет `registerreport.Dataset`.
- «Торговля и сервис», «Автобизнес» и крипто объявляют SDK 12.0.0.

## 11.10.0 — 2026-12-22

- `configuration.MetaMigrator` — необязательный метод `MetaMigrations()` конфигурации: её таблицы в мета-базе со своей историей миграций ([правила](../../db/migrations/README.md#мета-база)). `configuration.EmbeddedMetaMigrations` отдаёт встроенные `db/configuration/<имя>/meta/`, `migration.MetaSource` и `sdktest.NewMetaDatabase` готовят мета-базу в тестах. Сервер и воркер при старте сверяют версии мета-базы и не запускаются на неподготовленной. Конфигурация крипто требует SDK 11.10.0: ей теперь принадлежат `merchant_api_key_index`, `public_checkout_refs` и `checkout_domains`.

## 11.7.0 — 2026-12-21

- `AutoDocument.Print(build, forms...)` даёт декларативному документу [печатные формы](../systems/printing-system.md): маршруты печати, кнопку на форме и собственный шаблон тенанта. `registry.PrintDataBuilder[PT]` заполняет форму из проекции чтения документа. Для форм: `printing.HorizontalSignatures` и `printing.PrintSignatureBlock`, `render.FormatMoney`, `types.CheckedAddInt64`, `postgres.CurrencyUnits` (код и знаки после запятой валют) и `postgres.TenantLocation` (часовой пояс тенанта, по которому называется день документа). «Торговля» 6.2.0 требует SDK 11.7.0: печатают расходная накладная и заказ покупателя.

## 11.4.0 — 2026-12-21

- `accumulation.Register.Control(check)` даёт регистру своё правило о том, что оставляет проведение: проверка идёт в транзакции проведения и отмены проведения после записи регистров, при взятых блокировках комбинаций, с документом и строками остатков ([контроль](../systems/posting-engine.md#свой-контроль-регистра)). «Торговля» 6.1.0 требует SDK 11.4.0: так закрытый заказ не получает обратно ожидание и резерв.

## 11.3.0 — 2026-12-20

- `security.GetApplicableRules` возвращает политики записей контекста, которые относятся к действию над сущностью. «Торговля» (6.0.0, SDK 11.3.0) не подбирает строки заказа пользователю, у которого есть политики записей регистра «Заказы покупателей»: остатки регистра такими политиками не фильтруются.

## 11.2.0 — 2026-12-20

- Срез 035. [Обработки](../METADATA.md#обработки) регистрируются через `Registry.RegisterProcessing` и `registry.Processing[P]`. Пакет `processing` даёт `Command[P]`, `Result` и `Output`. Для фоновых команд используется `operation.Run[P]` из среза 034.
- Срез 034. `operation.Definition[P, R]` и `postgres.NewOperationQueue` дают фоновые операции с типизированными параметрами и результатом, повторным запуском по ключу, проверкой прав автора и контрольными точками. `tempfile.Service` и `postgres.NewTemporaryFiles` принимают файлы частями до запуска задания. Миграция 00011 заменена, нужна свежая база тенанта. [Условия выполнения](../systems/transactions.md#фоновые-операции).
- `middleware.BindTenant` возвращает `tenant.ErrTenantNotFound` для чужой конфигурации или надстройки и новую ошибку `tenant.ErrSchemaMismatch` для своего тенанта с несовместимой версией схемы. Крипто использует её в checkout и требует SDK 11.2.0.
- `schema.Dataset.Movements` — движения, которые открывает число отчёта. `registerreport.Dataset` заполняет его у остатков и оборотов, `nil` отключает [расшифровку](../systems/reporting-system.md#расшифровка). В метаданных отчёта появилось необязательное `drillDown`.
- `entity.StatusValue.Closed` отмечает статус, в котором работа с документом закончена, `entity.StatusModel.Closed(value)` это проверяет. История статусов считает [время в каждом статусе](../systems/document-statuses.md#что-делает-платформа) и останавливает счёт у закрытого документа. У заказа покупателя закрыты «Выполнен» и «Отменён».

## 11.1.0 — 2026-12-19

- Тег `meta:"default:<значение>"` задаёт [значение по умолчанию](../systems/extension-api.md#2-регистрация-новых-сущностей) реквизита или колонки табличной части. AutoForm подставляет его в новую запись и новую строку. В метаданных поля появилось необязательное `default`, в `metadata.FieldDef` — `Default`. Неподходящее значение вызывает панику при регистрации сущности.
- У контрагента «Юр. форма» по умолчанию «Юрлицо».

## 11.0.0 — 2026-12-19

Удалены дубли и неиспользуемые части инфраструктуры (аудит инфраструктуры, БД и SDK).

- `postgres.NewContextTxManager` удалён. Транзакцию тенанта из контекста открывает `tenant.ContextTxManager{}`.
- `http/v1.Catalog` удалён. Справочник из модели объявляет `registry.Catalog`.
- `postgres.WebhookBackoff` удалён вместе с интерфейсом `OutboxBackoffProvider`, который обработчик `OutboxRoute` мог реализовать через `BackoffFor`. Расписание повторов задаёт `RetryPolicyFor`, готовая политика вебхуков — `postgres.WebhookRetryPolicy`.
- Удалены методы без вызовов: `registry.Registry.BasisRules`, `handlers.BaseHandler.BindQuery`, `PublishBatch` у `postgres.NewOutboxPublisher()`.
- `POST /auth/refresh` не принимает тело: refresh-токен приходит только в httpOnly cookie. Контракт `RefreshTokenRequest` и признак `optionalRequest` у маршрутов удалены.
- Из HTTP-контрактов ушли схемы, которых нет ни в одном маршруте: `ErrorResponse`, `IntegrationAccountFields`, `IntegrationPoolFields`, `SecurityProfileListItem`, `UpdateExchangeRateRequest`, `UpdateSettingsSectionRequest`, `UserListItem`. Метаданные отчёта отдаёт только `GET /reports/:key/metadata`, дубль `/metadata/reports/:key` снят.
- У источника курсов (`rate_source`) больше нет `baseUrl` и `priority`: загрузка их не читала, запись через API не принимала. Колонки `cat_rate_sources.base_url` и `priority` удалены.
- `registry.Catalog`: необязательная ссылка справочника (`meta:"ref:…"`, `meta:"refs:…"` или родитель, без `binding`), которой нет в update, сохраняет прежнее значение, `null` её очищает. Раньше пропуск очищал ссылку. Пустая строка и нулевой UUID в такой ссылке отклоняются с кодом 400. У документов правило прежнее.
- Источники курсов объявлены через `registry.Catalog`: ответ содержит представление `integrationPool`, появились маршруты загрузки из файла `/catalog/rate-sources/import` и `/import/preview`.
- Платформа больше не заводит права, которые ничего не проверяет: `automation_*.*`, `admin.users`, `admin.roles`. Эти маршруты закрывает `system:admin`. Право `report:document-journal:read`, его выдача ролям, пункт меню и подпись журнала документов перешли в крипто.
- «Торговля и сервис», «Автобизнес» и крипто объявляют SDK 11.0.0.

## 10.0.0 — 2026-12-18

Удалены остатки механизмов, у которых нет рабочих потребителей (P0, P2 и продуктовые решения сводного аудита ядра).

- `domain.WithOutboxEvents(entityName, publisher)` больше не принимает резолвер валюты. Его не реализовывал ни один сервис, поэтому `domain.CurrencyMetadataResolver` и `domain.CurrencyInfo` удалены. Вместе с ними из событий outbox и CEL-окружения правил автоматизации ушли `currency` и `humanAmounts`. Шаблон суммы получает масштаб явно: `{{ money .doc.totalAmount 2 }}` ([движок автоматизаций](../systems/automation-engine.md#5-точные-суммы-в-условиях-и-шаблонах)).
- `numerator.Generator` и `numerator.MockGenerator` потеряли `SetNextNumber` и `SetNextNumberFunc`.
- `metadata.FieldDef.Options` удалён. Варианты значений перечисления передаёт `EnumValues`.
- `entity.Catalog` и `entity.Document` больше не продвигают `IsDeleted`, `MarkCDCDeleted` и `ClearCDCDeleted` из `CDCFields`. Поля `DeletedAt` и `TxID` остались.
- В `reportConfig` правила автоматизации больше нет `fileFormat`: рассылка всегда строит XLSX.
- `reports/schema.Dataset` потерял `BaseTable`, `ScopeDimensions`, `SelectableFields()` и `DefaultSelectedFields()`. Простой набор данных читает источник `base` из `Sources`. В метаданных отчёта больше нет `scopeDimensions`.
- `registers/information.Schema.IndexedColumns()` удалён. Индексы строятся по `Field.Indexed` и `Field.Columns()`.
- `security.PolicyEngine` потерял `EvaluateForList` и `RequireAvailableFields`, `security.FieldPolicy` — `ValidateFieldChanges`, `security_profile.SecurityProfile` — `GetFieldPolicy`. Действуют `CheckProjection`, `ValidateWrite` и `security.GetFieldPolicy(ctx, …)`.
- `printing.PrintTableRow.Money`, `printing.PrintTotalLine.Money` и тип `PrintMoney` удалены: это остаток XLSX-печати, удалённой раньше.
- `json.Encoder.SetIndent` удалён. `SetEscapeHTML` остаётся: его требует кодек Gin.
- `security.DataScope.SetDimension` удалён вместе с `security_profile.DimensionResolver`, который его вызывал: ни одного резолвера не было. Ограничения строк задаёт только профиль, `readaccess.BuildSecurityContext` и `NewPrincipalLoader` больше не принимают резолверы.
- `metadata.EntityActionUI.ListRow` удалён. Общий интерфейс размещает действия через `FormToolbar` и `ToolbarMenu`.
- `posting.Engine.OnBeforePost` и `OnAfterPost` удалены. Проверки используют `Postable.CanPost`, CEL-правило `post` или `Engine.ValidateInTransaction` через `Server.PostingModules`. Надёжная реакция на проведение использует событие `posted` в outbox, локальные коллбэки регистрируются через `tx.OnCommit` из активной транзакции сервиса, команды или `RegisterRecorder`.
- Удалены все методы `entity.Attributes`, кроме `Scan` и `Value`, а также `GetAttribute` и `SetAttribute`, которые `entity.Catalog` и `entity.Document` получали от `BaseEntity`. Доступ к JSONB-реквизитам идёт напрямую через карту, типизированные реквизиты объявляются через `registry.Extend`, `ExtendPart` и `AddPart`.
- Фасад `json` и JSONB-кодеки `postgres` возвращают ошибку при сериализации и чтении `time.Duration`. В JSON-структуре такое поле исключается тегом `json:"-"`. Длительность передаётся числом с единицей в имени поля, например `retryDelaySeconds`.
- `urlsafe.ValidatePublicURL` и `urlsafe.ResolvePublicURL` отвергают IPv6 с зоной, некорректные ответы DNS, адрес метаданных IPv6, запрещённые переходные и site-local IPv6-диапазоны, а также частные и зарезервированные IPv4 в NAT64; IP для закрепления канонизируется, завершающая точка DNS-имени игнорируется при проверке.
- «Торговля и сервис», «Автобизнес» и крипто объявляют SDK 10.0.0.

## 9.0.0 — 2026-12-18

- Остался один сервис документа. Прежний `domain.BaseDocumentService[T, L]` с одной типизированной частью удалён. `BaseHeaderDocumentService[T]` переименован в `BaseDocumentService[T]`, его конфигурация — в `BaseDocumentServiceConfig[T]`, конструктор — в `NewBaseDocumentService`. Табличные части загружаются и сохраняются вместе с шапкой через `Parts` (`domain.DocumentParts`).
- Удалено разрешение валюты документа. Его не реализовал ни один документ: `entity.CurrencyAware`, `ICurrencyAware`, `CurrencyAwareDoc`, `CurrencyResolveStrategy`, `documents.CurrencyResolver` и хуки инвалидации кэша у организации и договора. Валюту учёта нового документа даёт `catalog_repo.AccountingCurrency` (8.2.0).
- `json.CanonicalizeLegacyV1` удалён. `json.Canonicalize` даёт каноническую форму RFC 8785 с сохранением литералов целых и отклоняет дубликаты имён, битый UTF-8 и хвост после значения. Им считается fingerprint неподписанной транзакции (schema 1), синхронно с плагинами подписи.
- `entity.Definition.Validate` проверяет иерархию справочника и отклоняет:
  - иерархию у документа;
  - неизвестный `HierarchyType`;
  - отрицательный `MaxDepth`;
  - `FolderAsParentOnly` у `items_only`;
  - настройки иерархии при `Hierarchical: false`.
- `catalog_repo.BaseCatalogRepo` держит политику иерархии ([METADATA.md](../METADATA.md#стандартные-реквизиты-справочников)): плоский справочник не пишет `parentId`/`isFolder`, «группа» не меняется после создания, новый родитель не помечен на удаление.
- `v1.CatalogRouteHandler` требует метод `Hierarchical() bool`; его реализуют `handlers.CatalogHandler` и `domain.CatalogService`. `v1.RegisterCatalogRoutes` монтирует `GET /tree`, а контракты выпускают `<Name>TreeResponse` только у иерархического справочника.
- Регистрация справочника отклоняет DTO создания, изменения или чтения, где объявлены поля иерархии, которых у справочника нет: `parentId` у плоского и `isFolder` без групп.
- Проведение отклоняет запись регистра сведений, у которой `RecordBase` называет регистратором другой документ (`<регистр>: unexpected movement recorder`). Сверку движок делает через новый метод `information.RecordBase.RecordedBy`. Ссылка записи на собственный регистратор при записи в базе не ищется: её проверяет правило регистратора после сохранения документа.
- Цель составной ссылки в запланированном движении, которой нет в базе, отклоняется с регистром и полем в тексте: `<регистр>.<поле>: объект не найден`.
- «Торговля и сервис», «Автобизнес» и крипто объявляют SDK 9.0.0.

## 8.2.0 — 2026-12-17

- [Срез 033](../systems/posting-engine.md#суммы-в-валюте-учёта-срез-033) добавляет `register:"resource,currency=accounting"` и встраиваемую `registers/accounting.Unit` для регистров накопления и сведений.
- `postgres/catalog_repo.AccountingCurrency(ctx)` возвращает базовую валюту тенанта для нового документа. `registers/accounting.Convert` пересчитывает `types.MinorUnits` по прямой котировке с проверкой валют, точности и переполнения.
- Переход прикладных регистров и документов выделен в [задачи конфигураций](../automotive/accounting-amount-followups.md).

## 8.1.0 — 2026-12-17

- [Срез 032](../systems/configuration-layers.md#опции-полей-и-измерений-срез-032) добавляет тег `meta:"option:ключ"` для реквизитов, колонок табличных частей и измерений регистров. Привязка использует существующие объявления `registry.DeclareOption`.
- В метаданных справочников и документов появилось необязательное поле `disabledFields`. Применение механизма в [конфигурациях](../automotive/field-option-followups.md) вынесено в отдельные задачи.

## 8.0.0 — 2026-12-17

- Удалены `BasisType` и `BasisID` из `entity.Document`. Цель `registry.Basis` объявляет [поле Basis](../howto/new-document.md#ввод-на-основании) типа `entity.TypedRef`. Автоматические HTTP-контракты используют `basis` и `basisDisplay`.
- [Составные ссылки](../systems/extension-api.md#составные-ссылки) доступны в измерениях и ресурсах регистра сведений и в полях `Extend`, `ExtendPart`, `AddPart`.
- «Торговля и сервис», «Автобизнес» и крипто объявляют SDK 8.0.0. [Отдельные задачи конфигураций](../automotive/typed-ref-followups.md) описывают дальнейший переход прикладных связей.

## 7.0.0 — 2026-12-16

- Несовместимое изменение в `accumulation.New`. Каждое измерение и ресурс движения требует явного имени в теге `json`. Отсутствие имени, `-`, повтор или совпадение с JSON-именем поля `MovementBase` вызывает панику при объявлении регистра. Имя `recorder` зарезервировано для JSON и колонки.
- `accumulation.Field.JSON`, имена полей регистра в `/meta` и CEL используют имя из тега. Поддержка имён колонок в CEL регистров удалена. Права на поля и ключи полей отчётов остаются по колонкам.
- «Торговля и сервис», «Автобизнес» и крипто объявляют SDK 7.0.0.

## 6.2.0 — 2026-12-14

- Регистр накопления стал источником отчётов. Пакет `pkg/sdk/reports/registerreport` объявляет набор над виртуальной таблицей регистра: `Dataset(key, name, register, view)`. Поля, их права и параметры периода платформа выводит сама. В `pkg/sdk/reports/schema` добавлены `RegisterView`, виды `ViewMovements`, `ViewBalances`, `ViewTurnovers` и `ViewBalancesAndTurnovers` и параметры `ParamFromDate`, `ParamToDate` и `ParamAsOfDate`.
- У регистра есть право `register:<ключ>:read`. Отчёт по регистру требует его вместе с правом отчёта. Вкладка «Движения» документа без этого права регистр не показывает.
- `accumulation.Definition.RLSDimensions` связывает измерения RLS со ссылочными измерениями регистра, например `{"organization": "organization_id"}`. Отчёт и вкладка «Движения» применяют RLS, правила чтения и права на поля регистра до суммирования.
- `sdktest.ReportRoutes(group, registry, meta, policies)` подключает в тесте конфигурации обработчики отчётов сервера: метаданные, запрос, выгрузку и группировку.
- `Compiler.SetLocation` задаёт часовой пояс, в котором дата параметра периода означает сутки. Сервер берёт пояс из настройки тенанта `general.timezone`.

Конфигурация «Торговля» объявляет SDK 6.2.0.

## 6.1.0 — 2026-12-14

- В `pkg/sdk/reports/schema` добавлены `TypeTypedRef` и `Field.RefEntities` для составных ссылок наборов над справочниками и документами. Поддерживаются отбор по паре или виду и группировка по паре.

## 6.0.0 — 2026-12-13

- В `pkg/sdk/entity` добавлены `TypedRef` и `NewTypedRef(name, id)`. Допустимые типы именованного поля задаёт тег `meta:"refs:ключ|ключ"`. Встраиваемая заготовка и `ValidateRef` удалены из платформы.
- `posting.Engine.Post(ctx, doc, load, updateDoc)` принимает загрузчик сохранённого документа. Признак перепроведения и прошлая версия берутся из базы, а не из переданной модели. Удалены `Engine.PrepareMovementsInTransaction` и `posting.MovementPreparationHook`. Движок отклоняет проведение, если после планирования изменились движения запланированных регистров или заголовок регистратора у любого движения.
- `NewCatalogService` и `NewBaseDocumentService` подключают проверку составных ссылок сами. Сервис модели с составным полем, собранный до `Compose`, вызывает панику.

Все конфигурации репозитория объявляют SDK 6.0.0. Изменения публичного API вошли сразу в мажорную версию по дорелизному правилу. [Версионирование SDK](README.md#версионирование)

## 5.10.0 — 2026-12-13

- `RegisterDocumentRoutes` поддерживает необязательный `Idempotency-Key` на стандартных изменяющих маршрутах документов с `ReplayPresenter()`. Сохраняется только успех. Повтор читает текущее состояние с проверкой прав. С ключом и без него команда и представление ответа выполняются в одной транзакции, предел тела — 8 МиБ.
- Обработчик, который сам согласует запись с внешним хранилищем, может вернуть `true` из `KeepsOwnCommandBoundary() bool`. Групповая защита с обязательным ключом остаётся без второй обёртки.

## 5.9.0 — 2026-12-09

- `sdktest.OpenPoolWith` открывает пул с кодеками платформы после того, как функция поправила его настройки (например, поставила трассировщик запросов).

## 5.8.0 — 2026-12-09

- Поле регистра сведений с опцией `index` (`register:"resource,index"`, `register:"dimension,index"`) получает свой индекс. Индексировать можно ссылки и строки. `migration.InformationDDL` печатает `CREATE INDEX`, а `CheckInformationRegisters` требует индекс, который начинается с этого поля.
- `SliceLast` и `Records` принимают в фильтре индексированные ресурсы. Условие на ресурс в `SliceLast` проверяется для записи, действующей на момент среза, а не для более ранней. Фильтр по неиндексированному ресурсу по-прежнему отклоняется.

## 5.7.0 — 2026-12-08

- `information.Definition.Import` разрешает [фоновую загрузку из файла](../systems/data-import.md#регистры-сведений-из-файла) для независимого регистра.
- Платформенная миграция `00011_register_imports.sql` добавляет хранение заданий, частей и ошибок загрузки. Версия схемы платформы 11.

## 5.6.0 — 2026-12-08

- `entity.Owned` и `entity.Definition.Owner` объявляют [подчинённый справочник](../systems/subordinate-catalogs.md). Сервис поддерживает поиск живого элемента по паре владельца и кода через `GetByOwnerCode`.
- `domain.DeletionMarkPreLocker` (`PreLockDeletionMark`): репозиторий объявляет блокировку, которую каскад пометки берёт до строк ветви. Порт нужен репозиторию, который в `SetDeletionMark` берёт блокировку справочника или конфигурации.

## 5.5.0 — 2026-12-07

- `registry.Option` и `OptionSetting`, `NewOption`, `OptionEnabledByDefault`, `OptionDependsOn` и `DeclareOption` для функциональных опций базы и надстройки. `AutoCatalog.Option` и `AutoDocument.Option` привязывают создание к опции.
- `apperror` экспортирует `CodeOptionDisabled`, `CodeOptionNotFound`, `CodeOptionDependencyDisabled` и `CodeOptionDependentsEnabled`.
- Платформенная миграция `00010_functional_options.sql` добавляет `sys_functional_options`. Версия схемы платформы 10.

## 5.4.0 — 2026-12-07

- `registry` предоставляет `Point`, `DeclaredPoint`, `NewPoint`, `DeclarePoint` и `ReplacePoint` для точек замены поведения базы надстройкой.
- `trade` объявляет SDK 5.4.0 и версию базы 5.0.0. `customer_order.FillPrices` и `BeforeSave` принимают `pricing.LinePricer`. Надстройка `automotive` требует базу 5.0.0 и объявляет SDK 5.0.0.

## 5.3.0 — 2026-12-07

- `postgres/catalog_repo` предоставляет `LockCatalog` и `LockCatalogShared`. Иерархия и импорт используют тот же ключ таблицы.
- `trade` объявляет SDK 5.3.0 и версию базы 4.0.0. Порт `price_type.Reader` разделён на `Reader` и `Writer`. Из порта удалены `Currency` и `LockMain`. Надстройка `automotive` требует базу 4.0.0.

## 5.2.0 — 2026-12-07

- `catalogs/contract` предоставляет модель `Contract`, тип `ContractType` и значения `TypeSupply`, `TypeSale`, `TypeOther` для расширения договоров платформы. `trade` объявляет SDK 5.2.0.
- `sdktest.NewRouter` (только для тестов, без тега сборки) собирает роутер платформы с тестовыми заглушками и передаёт `RouteContext` модулям маршрутов. Тест конфигурации получает из него реестр метаданных с полями расширений, например для «Найти ссылки» и удаления помеченных.
- Хранилище поддерживает несколько расширений одного справочника или шапки документа. Фильтры и поиск списка учитывают колонки всех зарегистрированных расширений.

## 5.1.0 — 2026-12-06

- `types.PaletteChoice` и `types.PaletteChoices()` — палитра интерфейса в порядке выбора. Функция возвращает копию: конфигурация сверяет с ней свои CHECK-ограничения цвета, не меняя палитру платформы.

Крипто объявляет SDK 5.1.0, торговля и «Автобизнес» остаются на 5.0.0.

## 5.0.0 — 2026-12-06

- У `posting.MovementSet` методы `SetExtension` и `GetExtension` переименованы в `SetMovements` и `Movements`, поле `Extensions` закрыто. `Registers()` возвращает отсортированные ключи регистров с движениями. `SetMovements` с пустыми движениями удаляет ключ, а `IsEmpty()` возвращает `true`, если движений нет ни у одного регистра.
- `Engine.AddVisitor` вызывает панику, если в движке уже есть visitor с тем же `Name()`; так же `v1.InstallRegisters`, `accumulation.Install` и `information.Install`, если общий visitor регистров уже добавлен через `AddVisitor`. Движок запускает планирующий visitor один раз за проведение. Служебный ключ `accumulation.collected` удалён из набора. При прямом повторном вызове `accumulation.Visitor.CollectMovements` источники вызываются снова.

Все конфигурации репозитория объявляют SDK 5.0.0. Изменения публичного API вошли сразу в мажорную версию по дорелизному правилу. [Версионирование SDK](README.md#версионирование)

## 4.2.0 — 2026-12-06

- `registry.AddMovements[T]` объявляет источник движений надстройки к документу базы. `.Sources` связывает колонки конкретного регистра с политиками полей документа.
- `Extension.Read`, `PartExtension.ReadLine` и `AddedPart.Read` читают значения без создания слотов на документе.
- `v1.InstallRegisters` из `pkg/sdk/http/v1` подключает регистры и источники собранного реестра к движку проведения с общим контролем остатков.

## 4.1.0 — 2026-12-06

- `postgres.ConnectTenant` подключает tenant-базу по DSN и привязывает её пул и менеджер транзакций к рабочему контексту.
- `postgres.ErrTenantDSNInvalid` обозначает DSN, который не удалось разобрать.
- `postgres.ErrTenantDatabaseUnavailable` обозначает неудачное подключение или проверку соединения.
- `json.MarshalIndent` форматирует JSON с заданным отступом.
- `telemetry.ConfigureMetrics` настраивает метрики OpenTelemetry.
- `configuration.HTTPArtifact` описывает файл, сгенерированный из HTTP-контрактов.
- `configuration.None` возвращает пустую конфигурацию платформы.
- `configuration.MigrationOptions` собирает параметры миграции приложения.
- `migration.RunAll` применяет миграции tenant-базы и возвращает вывод.
- Команды `aml-*`, `integration-config` и `public-test-bootstrap configure-db` подключаются через `ConnectTenant` с настройками пула платформы, как сервер. Параметры DSN `pool_max_conns`, `pool_max_conn_lifetime`, `pool_max_conn_idle_time`, `pool_health_check_period` и `application_name` на них больше не действуют:
  - лимит соединений: 4 у `aml-*` и `integration-config`, 2 у `configure-db`;
  - соединение живёт час и закрывается после 30 минут простоя, проверка — раз в минуту;
  - имя в `pg_stat_activity` — `metapus`.

## 4.0.0 — 2026-12-04

### Миграции и тестовый кластер

- Миграции платформы идут подряд от 1 до 9 (`ExpectedSchemaVersion` — 9), крипто — от 1 до 4. Метабаза создаётся одной миграцией. При обновлении метабазу и tenant-базы разработчиков и тестовых стендов пересоздают.
- Удалены перенос общей истории goose, нумерация справочников при миграции и приём тенанта без конфигурации.
- `catalog_repo.CreateKeylessAccount` требует непустой код с непробельными символами.
- `configurationtest.Check` проверяет непрерывность нумерации миграций внешней конфигурации.
- Административный DSN тестового кластера передаётся через `METAPUS_TEST_ADMIN_DSN`.

### Удалено

- `posting.LineCounter`.
- Поле `SettlementMovements` и методы `AddSettlement` и `TotalCount` у `posting.MovementSet`. Движения всех регистров хранятся в `Extensions`.
- Метод `DeleteMovementsByRecorder` у `registers.BaseAccumulationRepo`.
- `postgres/catalog_repo.RateSourceKey`, `RateSourcesWithOwnKey` и `MoveRateSourceKeyToPool`.
- Поле `APIKey` у `registers/exchange_rate.Configuration`. Источник CoinGecko получает ключ из пула аккаунтов интеграций.
- Поле `Scale` у `filter.Item`. Масштаб для фильтрации берётся из серверных метаданных поля.

Все конфигурации репозитория объявляют SDK 4.0.0. Удаления вошли сразу в мажорную версию по дорелизному правилу, без периода `Deprecated`. [Версионирование SDK](README.md#версионирование)

## 3.14.0 — 2026-12-04

Только добавления. Конфигурации для SDK 3.0.0–3.13.0 совместимы.

- `configuration.Assemble` проверяет совместимость и собирает базу с надстройкой.
- `registers/accumulation.Visitor` собирает движения документа в набор проведения. Его можно вызвать в доменном тесте без БД.
- `postgres.NewRefResolverRepo` создаёт резолвер ссылок с проверкой прав чтения.
- `security_profile.SecurityProfile`, `security_profile.BuildSecurityContext` и `security.WithDataScope` позволяют собрать контекст тестового профиля с RLS и FLS через публичный API.

## 3.13.0 — 2026-11-30

- `registry.AddPart[T, L](addOn, key, label)` объявляет собственную табличную часть надстройки у документа `registry.Document`. `AddedPart.Of` даёт доступ к строкам, `AddedPart.OnWrite` вызывается после их проверки в транзакции записи.
- Платформа добавляет часть в HTTP-контракты и метаданные документа, хранит её строки в таблице надстройки и применяет к ним политики полей, фильтры, поиск ссылок и удаление помеченных.
- `entity.Definition.Validate` отвергает документ, у которого две части (`Parts` и `DerivedParts`) дают один префикс фильтра: имя части и её snake_case-форму, например `visitReasons` и `visit_reasons`. Фильтры списка принимают префикс части в обоих видах.

## 3.12.0 — 2026-11-30

- `registry.ExtendPart[T, L, E](addOn, partKey)` и `registry.PartExtension` добавляют реквизиты к строкам объявленной табличной части документа. `OfLine` возвращает значение по `line_id`, `OnWriteLine` выполняется после проверки полей и валидации при записи частей. Реквизиты доступны в DTO, метаданных формы и политиках табличной части. Пропущенный реквизит сохраняет значение, явный `null` очищает его.
- Контракт расширения маршрута объединяет шапку и части одной надстройки. Базовый ответ объявляет `responseParts`. Расширение предоставляет `requestPartSchemas` и `responsePartSchemas`. [Слои приложения](../systems/configuration-layers.md#этап-b-реквизиты-надстройки).

## 3.11.0 — 2026-11-28

Реквизиты надстройки к документам базы и платформы (этап B, срез 2). Только добавления: конфигурации для 3.0.0–3.10.0 совместимы.

- `registry.Extend[T, E](addOn, group)` принимает и документ, объявленный `registry.Document`: реквизиты `E` становятся реквизитами шапки. Данные — в таблице надстройки `<таблица документа>__<надстройка>` «один к одному» с шапкой (`id` — PK и FK с `ON DELETE CASCADE`), её создаёт миграция надстройки. Платформа пишет строку вместе с шапкой в одной транзакции при каждой записи, проведении при записи и перепроведении после правки; проведение, отмена проведения и пометка удаления сохранённого документа оставляют её как есть. Реквизиты отдаются плоско в запросах и ответах (включая `PUT /:id/repost`), списке, фильтрах и поиске, в форме (группа `group`) и под политиками полей документа. Движения документа остаются движениями базы. Имя надстройки не может совпадать с ключом табличной части документа: у них одна схема имени таблицы.
- Ограничение `registry.ExtensibleModel[T]` — модель справочника или документа, которую расширяет `Extend`; оно заменило `CatalogModel[T]` у `Extend` и `registry.Extension`. Вызовы `Extend[T, E]` с выводом типа не меняются ([слои приложения](../systems/configuration-layers.md#этап-b-реквизиты-надстройки)).
- HTTP-контракты документа: `<Документ><Надстройка>Request` и `Response`, маршруты `extends: true` для чтения, создания, изменения и перепроведения.

## 3.10.0 — 2026-11-27

Реквизиты надстройки к справочникам базы и платформы (этап B, срез 1). Только добавления: конфигурации для 3.0.0–3.9.0 совместимы.

- `registry.Extend[T, E](addOn, group)` и `Registry.RegisterExtension` — надстройка объявляет свои реквизиты `E` (структура с тегами `db`/`json`/`meta`, как у модели) к справочнику модели `T` своей базы или платформы. Данные — в таблице надстройки `<таблица справочника>__<надстройка>` «один к одному» (`id` — PK и FK на таблицу справочника с `ON DELETE CASCADE`), её создаёт миграция надстройки. Платформа читает и пишет строку вместе с элементом в одной транзакции и отдаёт реквизиты плоско, рядом с реквизитами справочника: в запросах и ответах, списке и фильтрах, форме (группа `group`), загрузке из файла и политиках полей. `Extension.OnWrite` — хук записи для вычисляемых реквизитов, `Extension.Search` — поиск списка по колонке расширения, `Extension.Of` — значение расширения у элемента. Типы `registry.Extension`, `registry.ExtensionRegistration` ([слои приложения](../systems/configuration-layers.md#этап-b-реквизиты-надстройки)).
- HTTP-контракты: расширение даёт контракты `<Справочник><Надстройка>Request` и `Response` во фронтенд-файлах надстройки и маршруты с `extends: true`, которые `registerHTTPRoutes` вливает в маршруты базы.

## 3.9.0 — 2026-11-27

Декларативные RLS-измерения и лимитирование HTTP-маршрутов конфигураций. Только добавления: конфигурации для 3.0.0–3.8.0 совместимы.

- `entity`: поле `Definition.RLSDimensions` (`map[string]string` имя измерения → SQL-колонка) — единый источник правды для Row-Level Security справочников и документов. Репозитории (`catalog_repo.NewCatalogRepoForDefinition`, `document_repo.NewDocumentRepoForDefinition`), метаданные чтения и регистрация маршрутов автоматически читают `Definition.RLSDimensions` и проверяют наличие колонок на старте процесса.
- `http/middleware`: `RateLimit(rps, burst)` — токен-бакет лимитирование по IP для публичных и API-key маршрутов конфигураций.
- Платформенная миграция `00010_idempotency_archive_index.sql`: частичный индекс `idx_sys_idempotency_archive_pending`; `ExpectedSchemaVersion` = 10.

## 3.8.0 — 2026-11-27

Слои приложения: базовая конфигурация и надстройка. Только добавления: конфигурации для 3.0.0–3.7.0 совместимы.

- `configuration.AddOn` — конфигурация, построенная на базовой (`Base`, `BaseVersion`); `configuration.Versioned` — базовая конфигурация с версией (`Version`), на которую строятся надстройки. Платформа собирает базу и надстройку в одно приложение, проверяет совместимость версий, ведёт отдельные истории миграций и записывает надстройку у тенанта ([слои приложения](../systems/configuration-layers.md)).
- Метамиграция `00003_tenant_addon.sql`: `tenants.addon`, `tenants.addon_schema_version`.

## 3.7.0 — 2026-11-27

Последовательности документов. Только добавления: конфигурации для 3.0.0–3.6.0 совместимы.

- `entity`: `SequenceRule` (`In`, `Restores`), `SequencePeriod` и поле `Definition.Sequence`. Репозиторий документа поддерживает границу последовательности: проведение документа последовательности задним числом сдвигает её назад, закрывающий документ проводится, только пока граница не раньше его периода, и сдвигает её на конец периода. Объявленный закрывающий документ отдаёт состояние на `GET /document/<route>/:id/sequence` ([последовательности документов](../systems/document-sequences.md)).
- `posting.CodeSequenceNotRestored` (`SEQUENCE_NOT_RESTORED`, 422).
- Платформенная миграция `00009_sequence_boundaries.sql`: `sys_sequence_boundaries`; `ExpectedSchemaVersion` = 9.

## 3.6.0 — 2026-11-27

Статусы документов. Только добавления: конфигурации для 3.0.0–3.5.0 совместимы.

- `entity`: `StatusModel`, `StatusValue`, `StatusTransition` и поле `Definition.Statuses`. Документ объявляет колонку статуса, начальный статус, статусы с названиями и разрешённые переходы, у перехода может быть своё право `<вид>:<ключ>:<действие>`. Репозиторий документа (`document_repo.NewDocumentRepoForDefinition`) проверяет модель при каждой записи и пишет историю статусов. Объявленные документы отдают её на `GET /document/<route>/:id/status-history`, а право перехода появляется в редакторе ролей ([статусы документов](../systems/document-statuses.md)).
- Платформенная миграция `00008_document_status_history.sql`: `sys_document_status_history`; `ExpectedSchemaVersion` = 8.

## 3.5.0 — 2026-11-26

Регистры сведений. Только добавления: конфигурации для 3.0.0–3.4.0 совместимы.

- Новый пакет `registers/information`: `New[R]`, `Register[R]`, `Definition`, `Periodicity` (`NonPeriodic`, `Second`, `Day`), `Mode` (`Independent`, `Recorder`), `RecordBase`, `Schema`, `Field`, `FieldType`, `Filter`, `Declared`, `Install`. Независимый регистр пишут `Set` и `Delete`, подчинённый — проведение документа (`Register.Record` в `RegisterMovements`). Запросы: `SliceLast`, `Records`, `RecordsOf`.
- `registry.Registry.RegisterInformation`, `InformationRegisters`: сервер подключает подчинённые регистры к проведению, миграция тенанта сверяет таблицы с объявлением.
- `registers`: `InformationStore`, `NewInformationStore`; `migration`: `InformationDDL`.
- `registers/accumulation`: `Movements.Recorder`, `Movements.Fail`, `Collect` — общий сборщик записей документа для регистров разных видов.

## 3.4.0 — 2026-11-26

Ввод на основании. Только добавления: конфигурации для 3.0.0–3.3.0 совместимы.

- `registry`: `Basis`, `BasisRule`, `Registry.RegisterBasis`, `Registry.BasisRules`. Правило заполняет новый документ из другого. Платформа отдаёт черновик на `GET /document/<цель>/based-on/<ключ источника>/:id` (права `<цель>:create` и `<источник>:read`; источник читается с политиками пользователя, черновик не сохраняется) и добавляет пункт «Создать на основании» в метаданные источника (`createBasedOn`).
- Объявленные документы (`registry.Document`) принимают и возвращают `basisType` и `basisId`.

## 3.3.0 — 2026-11-26

Контроль отрицательных остатков декларативных регистров. Только добавления: конфигурации для 3.0.0–3.2.0 совместимы.

- `registers/accumulation`: `Definition.NonNegative` — проведение, перепроведение и отмена проведения не уводят ресурс регистра остатков ниже нуля. Платформа блокирует комбинации измерений документа в общем отсортированном порядке и после записи всех регистров отказывает ошибкой с кодом `CodeInsufficientBalance` (`INSUFFICIENT_BALANCE`, 422) и деталью `shortages` (`Shortage`, `DimensionValue`). Приход в уже отрицательный остаток проходит.
- `Declared.BindNames` — имена ссылок в сообщении о нехватке через `RefResolver` платформы; сервер привязывает его сам.
- `posting`: движок вызывает новые `PostingController.BeginControl` (до сторно) и `PostingCheck` (после записи регистров) у recorders, которые их реализуют.

## 3.2.0 — 2026-11-26

Декларативные регистры накопления. Только добавления: конфигурации для 3.0.0 и 3.1.0 совместимы.

- Новый пакет `registers/accumulation`: `New[M]`, `Register[M]`, `Definition`, `Kind` (`Balances`, `Turnovers`), `Schema`, `Field`, `FieldType`, `Filter`, `Source`, `Movements`, `Declared`, `Install`. Регистр объявляется структурой движения с тегами `register:"dimension"` и `register:"resource"`; платформа сама хранит движения и остатки, проводит регистр, показывает «Движения документа» и отвечает на запросы `Balances`, `BalancesAt`, `Turnovers`.
- `registry.Registry.RegisterAccumulation`, `AccumulationRegisters` — регистрация регистра; сервер подключает его к проведению, миграция тенанта сверяет его таблицы с объявлением.
- `registers`: `AccumulationStore`, `NewAccumulationStore` — хранилище декларативных регистров, для тестов, которые проводят без сервера.
- `migration`: `AccumulationDDL` — SQL таблиц и триггеров регистра для миграции конфигурации.
- `entity.MovementBase.Header` — общие поля движения для обобщённого кода.
- Платформенная миграция `00006_accumulation_registers.sql`: общие функции триггеров `sys_accumulation_balances` и `sys_accumulation_movements_immutable`; `ExpectedSchemaVersion` = 6.

## 3.1.0 — 2026-11-22

Расширенный слой: всё, что использует крипто-конфигурация, которая теперь, как и «Автозапчасти», импортирует из платформы только `pkg/sdk`. Только добавления, поэтому конфигурации для 3.0.0 совместимы. Версия ещё не выпущена (тега нет), поэтому сужение слоя вошло в неё же.

- Новые пакеты: `appctx`, `tenant`, `tx`, `tenantdb`, `json`, `logger`, `secretbox`, `demoseed`, `numerator`, `workerjob`, `security`, `security_profile`, `readaccess`, `readpolicy`, `domain`, `audit`, `cursor`, `filter`, `eventlog`, `notifications`, `settings`, `command`, `registers/exchange_rate`, `reports/{schema,contract,compiler}`, `printing`, `printing/render`, `integrations/{transport,profiles,providerpolicy,integrationapp}`, `urlsafe`, `http/{v1,handlers,middleware,dto,httpvalue,jsoncodec}`, `postgres`, `postgres/{catalog_repo,document_repo,integration_repo,filter,keyset,numerator}`, `migration`, `metadata`, `telemetry`, `envconfig`, `secretfile`.
- Дополнены `id`, `types` (`RawAmount` и конструкторы), `apperror`, `entity`, `integrations` (аккаунты, пулы, провайдеры, учётные данные), `contracts` (`Request`, `Response`, `RouteContract`, `Routes`, `Registry`), `registers` (`ExchangeRateRepo`), `configuration` (`Compose`, `HTTPArtifacts`, `HTTPContractBundles`, `Permissions`, `Extensions`).
- `posting`: `DocumentLocker`, `NewLockingEngine` — движок с блокировкой документов; `NewEngine()` по-прежнему без неё.
- `migration`: `PlatformSchemaVersion`, `CompatiblePlatformSchema`, `HighestVersion` — версии схемы для проверки тенантов конфигурацией.
- `http/middleware`: `BindTenant` — привязка тенанта для маршрутов, которые находят его сами; `http/v1`: `RouteContext.ProtectedGroup`, `RouteContext.Authenticated` — группы под своим префиксом с цепочкой платформы.
- `postgres`: `ReferenceResolver.Resolve(ctx)` — без неиспользуемого аргумента-пула.
- `secretbox`: `Seal`, `Open`, `Ready`, `ErrNotConfigured` — учётные данные шифрует платформа своим ключом; `encryption` с ключом-параметром в фасад не вынесен. `postgres/catalog_repo`: `AccountCredentials`, `PoolAccountKeys`, `AccountKeysOf`; ключ шифрования интеграций (`IntegrationEncryptionKey`), `PoolMemberIDs` и `AccountKeyNamesOf` с шифротекстом-параметром не вынесены.
- `postgres/catalog_repo`: `PoolProvider`, `AccountPoolIDs`, `PoolsSharingAccounts`, `AccountProvider`, `ProviderAccountIDs`, `UsableAccountIDs`, `RequireUsableAccount`, `LockUsableAccount`, `CreateKeylessAccount` — конфигурация читает пулы и аккаунты интеграций через платформу, а не SQL по её таблицам.
- Новый пакет `demoseed`: `Currency`, `EnsureCurrency`, `RateMapping`, `MapRate`, `Notification`, `TelegramNotification` — демо-валюты, привязки курсов и уведомление в Telegram для сида конфигурации.
- `postgres`: `OutboxRecord`, `EnqueueOutbox`, `PendingOutboxPayloadValues` — запись в outbox и проверка ожидающих сообщений без SQL по `sys_outbox`; `OutboxStatusPending` не вынесен.
- `eventlog`: `CategorySystem`; `notifications`: `SeverityWarning`; `NotificationRepo.UsersNotifiedWith` — получатели события по атрибуту уведомления. `NotificationRepo.CreateBatch` больше не теряет ошибку закрытия пакета, а пустой пакет ничего не отправляет.
- `postgres`: `UserCard`, `UserCards`, `ActiveAdminIDs` — email и отображаемое имя пользователей и активные администраторы без SQL по `auth_users`.
- `postgres`: `CurrencyCodes` — ISO-коды валют по ID без SQL по `cat_currencies`.
- Новый пакет `launch`: `Build`, `Option`, `WithExtensions`, `Server`, `Worker`, `Tenant`, `Seed` — `main` команд конфигурации без `internal/bootstrap`.
- `postgres/catalog_repo`: `RateSourceKey`, `RateSourcesWithOwnKey`, `MoveRateSourceKeyToPool` — перенос собственного ключа источника курсов в пул интеграций без SQL по `cat_rate_sources`.
- `postgres/catalog_repo`: `RenameAccountKey` — переименование сохранённого ключа аккаунта интеграции без выдачи значения конфигурации.
- `integrations`: `CredentialField.Optional` — ключ, который аккаунт может не указывать (например, токен сети, не входящей в подписку); аккаунту по-прежнему нужен хотя бы один ключ.
- `sdktest` (только для тестов): `Migrate`, `OpenPool`, `NewTxManager`, `TxManager`, `TxOptions`, `WithPool`, а с тегом `integration` — `NewTenantWithMigrations`, `Tenant.Context`, `NewExchangeRateDatabase`. Менеджер транзакций над сырым пулом, `ManagedPool` и `RunAll` в рабочие пакеты не вынесены.

## 3.0.0 — 2026-11-22

Первая версия фасада. Прежние `pkg/extension.ExtensionAPIVersion` и `internal/platform.ExtensionAPIVersion` (2.0.0) содержали только номер и нигде не проверялись; они удалены.

- `pkg/sdk`: `APIVersion`, `Compatible`.
- `entity`, `id`, `types`, `apperror`: модель справочников, документов и движений регистров, идентификаторы, `Quantity`, `MinorUnits`, ошибки.
- `registry`: `Catalog[T]`, `Document[T]`, `Registry`, `Presentation`, `MovementSourceProvider`.
- `posting`: `Module`, `Engine`, `Postable`, `MovementSet`, `RegisterVisitor`, `RegisterRecorder`, `PostingValidator`, `NewEngine` (для тестов).
- `registers`: `BaseAccumulationRepo`, `NewBaseAccumulationRepo`.
- `configuration`: `Configuration` (с новым методом `APIVersion`), `Server`, `Worker`, `ServerEnv`, `WorkerEnv`, `SeedEnv`, `TenantEnv`, `TenantWorker`, `OutboxRoute`, `Component`, `Cleanup`, `EmbeddedMigrations`.
- `integrations`: `Catalog`, `PoolConsumer`. `contracts`: `Bundle`.
- `sdktest`: `Check`, `NewTenant` (тег `integration`).
