# Добавление учётного документа

> **TL;DR:** Выберите жизненный цикл документа, опишите модель и движения, подключите service/repository, capabilities, DTO и HTTP-контракты; generic UI использует зарегистрированные возможности.
> **Тип:** How-To
> **Аудитория:** Developer
> **Связанные:** [Справочник](new-entity.md), [Posting Engine](../systems/posting-engine.md)

## 1. Выбор рабочего аналога

Текущая кодовая база содержит crypto-документы. Прежний пример возврата поставщику зависел от удалённых складов, номенклатуры, строк товаров и StockVisitor; он не является готовой основой нового документа.

| Сценарий | Аналог |
|---|---|
| Документ конфигурации, с табличными частями или без | `go run ./cmd/scaffold --type document [--parts ...]` и декларативная регистрация `v1.Document` ([Extension API](../systems/extension-api.md#2-регистрация-новых-сущностей)) |
| Документ без табличных частей с явной регистрацией | `configurations/crypto/domain/documents/crypto_invoice/` и `crypto_document_repo/crypto_invoice.go` (база — `document_repo/base.go`) |
| Системный внешний факт только для чтения | `configurations/crypto/domain/documents/crypto_network_operation/` и `handlers.NewReadOnlyDocumentHandler` |
| Денежный workflow без generic CRUD/post/unpost | `WithdrawalRequestRegistration` и `CustomDocumentRegistration` |
| Регистрация маршрутов и metadata | `configurations/crypto/content/document_registrations.go` |

Изучите целиком model, service, repository, handler и регистрацию выбранного аналога: разные документы имеют разные запреты на создание, проведение и отмену.

Для нового extension-документа используйте:

```bash
go run ./cmd/scaffold --name goods_receipt --type document --parts goods,services
```

Добавьте import пакета и `goods_receipt.Register(reg)` в `extensions/register.go`. Сервер и HTTP codegen используют общий список. Генератор создаёт document-модель с типами строк и регистрацию одной строкой `v1.Document[GoodsReceipt](presentation)`, которая выводит repository и service шапки и строк, DTO с обязательной update-version, capabilities и HTTP-контракты; плюс миграцию с таблицами частей. Без `--parts` документ создаётся без табличных частей. Identity берётся из `entity.Definition`. Специфические движения и бизнес-правила добавляются вручную.

## 2. Таблица и domain-модель

Создайте новую исходную goose-миграцию по [правилам миграций](../../db/migrations/README.md). Для существующей сущности меняется владеющая миграция до production; заполненное окружение обновляется отдельно оператором.

Модель в `internal/domain/documents/<name>/` встраивает `entity.Document`. Этот тип содержит ID, номер/дату, audit, posted/version, basis и description, но **не OrganizationID**. Добавляйте организацию, merchant/token/wallet и другие измерения явно с FK и `meta:"ref:…"`. У ключа строки `LineID` тег `meta:"type:id"`.

Табличная часть нужна только когда она есть в бизнес-модели. Документ без строк не требует таблиц частей или товарных справочников. Колонки строки задаются тегами `db` её типа и должны совпасть с DDL таблицы части; при явной регистрации набор select/insert/update columns repository должен совпасть с моделью и DDL.

Поле, которое считается из соседних полей той же структуры (сумма строки, комиссия в шапке), объявляется формулой: ``Amount types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,calc:quantity*price"` ``. В формуле — JSON-имена числовых полей, числа, `+ - * /`, скобки и унарный минус; запятых нет, потому что `meta` делится по ним. Такое поле только для чтения: запрос его не принимает, сервер считает и хранит его при каждой записи документа, а форма пересчитывает на лету. Итог документа — поле шапки с формулой `sum(<часть>.<колонка>)`, например `meta:"label:Итого,calc:sum(items.amount)"`. Подробнее о правилах — в `docs/systems/extension-api.md`, раздел «Расчётные поля».

Если рассчитанное значение пользователь может исправить (сумма в накладной поставщика), вместо `calc` объявите `recalc`: форма пересчитает колонку, а сервер сохранит то, что пришло. Правила — там же, «Пересчёт редактируемой колонки».

ID выделяется в Go до INSERT и проведения. `Validate(ctx)` выполняет чистые проверки без SQL/RPC. Точные crypto amounts хранятся как `RawAmount`; HTTP DTO сохраняет строковый arbitrary-precision контракт. Для ERP MinorUnits и Quantity действуют [JSON-контракты](../reference/json-contracts.md).

## 3. Движения и проведение

Сначала ищите подходящий существующий регистр: часто хватает ещё одного измерения, [составной ссылки](../systems/posting-engine.md#составные-ссылки) или [реквизита](../systems/posting-engine.md#измерения-и-реквизиты). Новый регистр заводите, только если показали, чего не хватает ближайшему существующему и кто будет читать новый. [Допустимые причины](../../.agents/skills/metapus-architecture/references/patterns.md#5-регистр-накопления-декларативный-или-visitor--recorder)

[Режим движений](../systems/posting-engine.md#3-режим-движений-при-перепроведении) при перепроведении задаёт конфигурация: в торговле и автосервисе — перезапись, в криптопроцессинге — сторно. Для новой конфигурации уточните его у архитектора. Декларативный регистр поддерживает только перезапись.

Для декларативного регистра реализуйте `posting.Postable` и `accumulation.Source`. В методе `RegisterMovements(ctx, out)` добавляйте движения в `out` через методы регистра, например `Receipt` и `Expense`. В регистрации конфигурации передайте регистр в `reg.RegisterAccumulation`. [Приходная накладная trade](../../configurations/trade/domain/documents/goods_receipt/model.go)

Генерация движений детерминирована и не вызывает внешние сервисы. Движок собирает движения, проверяет остатки и записывает их в общей транзакции. Для ручного регистра со своим форматом движений подключите его visitor и recorder через `posting.Module`. [Движок проведения](../systems/posting-engine.md)

Проверьте `CanPost` и, если факт нельзя отменять, `CanUnpost`. Финансовая корректировка settled-факта может требовать нового компенсирующего документа; generic Unpost не является универсальным механизмом бизнес-отмены.

## 4. Repository и service

Используйте `domain.BaseDocumentService` и соответствующий repository. Табличные части, сколько бы их ни было, он загружает и сохраняет вместе с шапкой через `Parts` (`document_repo.NewPartStore`, его подключает декларативная регистрация; ручной repository может реализовать `domain.DocumentParts` сам, как `crypto_sweep`).

В `Build(deps v1.DocumentDeps)` создайте repository, service и handler; подключите policy engine, audit и outbox decorators по выбранному аналогу. Базовый document service задаёт lifecycle: `BeforeCreate/Update/Delete` и выдача номера выполняются в транзакции/savepoint; `TransactionCreate/Update/Delete` — после записи и до внешнего коммита. Ошибка обязательного хука откатывает и запись, и изменения `Before*`, даже если внешний command обработал ошибку. Для пометки удаления доступны `TransactionSetDeletionMark` и `TransactionClearDeletionMark`. `CreateAndPost` и `UpdateAndRepost` завершают соответствующие create/update hooks в транзакции проведения.

Бизнес-изменение, обязательный аудит и enqueue должны быть атомарны. RPC, подпись и доставка выполняются вне короткой DB-транзакции через durable workflow.

Документ, который создаёт и проводит только системный workflow, регистрируется только для чтения: capabilities без create/update/post и `handlers.NewReadOnlyDocumentHandler` с DTO.

## 5. Регистрация, capabilities и транспорт

Модель предоставляет `EntityDefinition() entity.Definition`. Регистрация встраивает `v1.EntityRegistration[Model]`: identity, таблица и metadata-структура получаются из модели. `Build` собирает инфраструктуру, `HTTPContracts()` связывает конкретные DTO с разрешёнными capabilities. Для списка и детали с разными проекциями используйте `spec.EntityWithDetail[CreateDTO, UpdateDTO, ListDTO, DetailDTO]`. Optional contracts добавляют presentation, RLS/search fields и actions. Это общий способ для встроенных документов и расширений.

Каждая коллекция модели (срез структур) объявляется в Definition. Табличная часть со своей таблицей — `Parts: []entity.Part{{Key: "lines", Field: "lines"}}`: таблица называется `<Table>__<Key>`, `Field` — JSON-имя коллекции. Коллекция без своей таблицы указывается в `DerivedParts`. Без объявления регистрация метаданных отказывает. В SQL репозитория используйте `Definition.MustPartTable(key)`.

`RegisterDocumentRoutes` публикует только разрешённые capabilities и поддержанные handler-интерфейсы. Явно закройте неподдерживаемые Create/Delete/Post/Unpost. Копирование, наоборот, включите сами: `Copy: true` ([правила](../systems/extension-api.md#2-регистрация-новых-сущностей)). Для отдельного workflow используйте `CustomDocumentRegistration`.

Подключите фабрику через `configurations/crypto/content/register.go`. Права `document:<key>:*` для открытых capabilities и объявленных действий создаёт `tenant migrate` (`cmd/crypto-tenant`) и выдаёт роли admin; назначения другим ролям — через seed. Опишите Create/Update/Response DTO, mapper, version и read projection. Стандартные HTTP method/path выводятся из Definition и capabilities. Custom workflow-команды добавляются в bundle той же регистрации. Codegen собирает bundles из общего factory registry; отдельного списка документов в `internal/infrastructure/http/contracts` нет. Обновите generated artifacts:

```bash
go run ./cmd/http-contracts
go run ./cmd/http-contracts -check
```

### Ввод на основании

Добавьте поле в модель цели. В `refs` перечислите через `|` ключи всех разрешённых источников.

```go
Basis entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:customer_order"`
```

В миграции цели объявите `basis_type TEXT`, `basis_id UUID` и `CHECK ((basis_type IS NULL) = (basis_id IS NULL))`. Документам без основания эти колонки не нужны. При регистрации правила платформа проверяет, что поле допускает указанный источник.

Документ, который заполняется из другого («Создать на основании»), объявляется правилом рядом с регистрацией: `reg.RegisterBasis(registry.Basis("Расходная накладная", goods_issue.FromCustomerOrder))`. Функция заполнения получает источник и пустой черновик цели: `func(ctx, source *S, target *T) error`. Она копирует, что нужно, может читать регистры (сколько заказ ещё ждёт), но ничего не пишет. Связь с источником платформа кладёт в `Basis` цели. Если источника нет в списке `Basis`, она берёт единственную обычную ссылку цели на него, например `CustomerOrder.WorkOrderID`. Оба документа объявлены через `registry.Document` ([`basis.go`](../../internal/infrastructure/http/v1/basis.go)).

- Маршрут черновика: `GET /document/<цель>/based-on/<ключ источника>/:id`. Право — `<цель>:create` и `<источник>:read`. Источник читается так же, как при `GET`: с политиками записей и полей пользователя. Черновик не сохраняется, у него уже заполнены основание (`basis` с полями `refType` и `refId`) и дата.
- Ссылочные реквизиты шапки можно задать до заполнения: `GET …/based-on/work_order/:id?warehouseId=<id>` вернёт выдачу для этого склада. Имя параметра — имя реквизита в JSON. Неизвестный реквизит, реквизит другого типа, связь с источником и пустое или неверное значение дают 400. На странице новой формы те же параметры пишутся с префиксом: `?basisType=…&basisId=…&basis.warehouseId=<id>`, адрес собирает [`basedOnUrl`](../../frontend/lib/basis-choice.ts).
- Контракт маршрута выводится в `HTTPContracts()` цели. Метаданные источника получают `createBasedOn`, и форма показывает кнопку «Создать на основании» со списком целей. Её нет, если создавать нечего: правил нет или у пользователя нет права на цель либо её опция выключена. Новая форма с `?basisType=<ключ>&basisId=<id>` загружает черновик, а при сохранении основание уходит вместе с документом.
- В теле запроса и ответа `basis` содержит пару или `null`. При доступности источника ответ также содержит `basisDisplay`. По полю `basis` строится «Структура подчинённости».

Для денежной команды определите обязательность `Idempotency-Key`, scope, fingerprint и replay; см. [жизненный цикл запроса](../guide/04-request-lifecycle.md).

## 6. Frontend

Generic list/detail маршруты находятся в `frontend/app/(main)/documents/[routePrefix]/`. Metadata и capabilities управляют доступными командами. Custom forms/renderers платформенных сущностей задаёт `frontend/lib/entity-registry-defaults.ts`, сущностей конфигурации — её `registerEntityOverlays(...)` (например, `frontend/configuration/crypto/lib/entity-overlays.ts`); отдельные list/workflow pages нужны только при специализированном сценарии.

API consumer использует generated wire types, Zod schemas и зарегистрированный route contract. AutoForm проецирует writable fields конкретного request DTO. Для custom формы подключите dirty state, валидацию и обработку version conflict по существующему аналогу. `useFormValidation` использует `data-field` для фокуса и отображения ошибки. `useShortcut` принимает `mod+s`/`mod+f` для macOS и Windows/Linux.

## Проверка

- [ ] SQL, модель и repository согласованы; ID известен до проведения.
- [ ] Режим движений соответствует конфигурации.
- [ ] Источники движений, visitor/recorder, balance checks и запреты отмены проверены профильными тестами.
- [ ] Create/Update/Post/Unpost публикуются только по capabilities; права и strict guard проверяются backend.
- [ ] Audit/outbox и business write находятся в одной транзакции; внешние вызовы вынесены в workflow.
- [ ] DTO и route contracts зарегистрированы, `go run ./cmd/http-contracts -check` проходит.
- [ ] `go build ./...`, профильные тесты; из `frontend`: `npm run typecheck`, `npm run lint`.
- [ ] В UI проверены список, ссылки, сохранение, ошибки, dirty state и допустимые действия.
