# 04. Жизненный цикл HTTP-запроса

> **TL;DR:** Router выбирает контур авторизации, handler проверяет DTO, application/domain выполняют сценарий, а repository использует tenant-транзакцию из context.
> **Тип:** Concept
> **Аудитория:** Developer
> **Связанные:** [Архитектура](02-architecture.md), [CRUD](../systems/crud-pipeline.md)

## Middleware

Глобальная цепочка в `internal/infrastructure/http/v1/router.go`:
`CORS → Recovery → Trace → Logger → ErrorHandler`.

У защищённого ERP API `/api/v1` далее выполняются `TenantDB → Auth → AdminGuard → SecurityContext`, затем инъекция authorized read service. Permission и sensitive-action guards назначаются маршрутам. Auth и checkout имеют собственные группы; Merchant Public API использует API key, Portal — JWT и merchant scope. WebSocket получает одноразовый ticket.

`TenantDB` выбирает пул по `X-Tenant-ID` и помещает `TxManager` в context. `Auth` проверяет JWT, tenant binding и серверное состояние сессии. `Trace` устанавливает `X-Request-ID`.

## Пример: `POST /api/v1/catalog/counterparties`

1. `CatalogHandler` выполняет строгий `BindJSON`: неизвестные поля, неверный регистр, повторные ключи и дополнительные JSON-значения отклоняются. DTO преобразуется в `counterparty.Counterparty`.
2. `CatalogService.Create` нормализует и проверяет вход до БД. В транзакции (или savepoint) проверяются RLS/CEL, повторная валидация, `BeforeCreate`, иерархия; затем вызывается `repo.Create`.
3. `BaseCatalogRepo` преобразует `db`-теги в map через reflection, строит INSERT через squirrel и выполняет его через `GetQuerier(ctx)`.
4. Обязательные `TransactionCreate`-хуки, в том числе аудит, выполняются до коммита. Их ошибка откатывает запись. `AfterCreate` ставится в `tx.OnCommit` и выполняется после внешнего коммита; его ошибка логируется.
5. Handler строит разрешённое представление ответа. Для catalog create/update запись и presentation входят в одну транзакционную границу: ошибка проекции не оставляет сохранённую запись с ошибочным HTTP-ответом.

## Ошибки

Handler передаёт ошибку в `c.Error(err)` и вызывает `c.Abort()`. `ErrorHandler` извлекает `apperror.AppError` и возвращает `code`, `message`, `details` с соответствующим HTTP status. Неизвестная ошибка возвращает 500 с общим сообщением; причина остаётся в серверном логе. Это собственный формат, не RFC 7807.

## Идемпотентность команд

`CommandIdempotency` назначается конкретным маршрутам, а не всему API. Catalog create/update допускают необязательный ключ; защищённые денежные команды могут требовать его. Точный охват задают `route_helpers.go` и регистрации специализированных маршрутов.

При `Idempotency-Key` middleware строит fingerprint из пути, нормализованного query и canonical JSON body. `application/command.Executor` сохраняет команду и результат в `sys_idempotency` в одной границе с бизнес-изменением. Повтор с другим fingerprint или незавершённая команда возвращают 409. При воспроизведении устанавливается `Idempotent-Replayed: true`; catalog replay заново проверяет доступ и строит разрешённое представление. Для справочников стабильные бизнес-ошибки могут сохраняться как результат; ошибки авторизации и временные серверные ошибки не кешируются таким способом.

### Команды документов

В `RegisterDocumentRoutes` ключ необязателен для создания (`POST ""`, включая `postImmediately`), записи (`PUT /:id`), перепроведения (`PUT /:id/repost`), проведения, отмены, пометки удаления и копирования (`POST /:id/post`, `/unpost`, `/deletion-mark`, `/copy`), а также мягкого удаления (`DELETE /:id`). Пакетные действия и собственные маршруты обработчика в эту группу не входят.

С ключом и без него сервер читает тело до открытия транзакции. Предел для этих команд — 8 МиБ, при превышении сервер возвращает 413 до вызова обработчика. Для ключа справочника остаётся 1 МиБ. Изменения документа и подготовка ответа выполняются в одной транзакции даже без ключа. Ошибка разрешения ссылок или дополнения ответа (`enrichReadResponse`) внутри транзакции откатывает запись.

При наличии ключа документ сохраняет только успех. При любой ошибке откатывается и строка `sys_idempotency`. Повтор выполняет команду с текущими правами и данными. Например, после пополнения кассы проведение может пройти. Это также исключает выдачу прежних сумм и названий из ошибки остатка после изменения прав и сохранение временного сбоя БД под видом ошибки валидации.

Повтор успеха не запускает команду. `ReplayPresenter` проверяет право чтения и заново загружает документ по `resource_id` с проверками RLS и CEL. После FLS он разрешает ссылки и дополняет ответ. Клиент получает текущее состояние с исходным статусом 201 или 200, при утрате доступа — 403 или 404. Исход `no_content` возвращает 204 без презентера. Правила действуют и после очистки сохранённого тела при архивации.

Граница подключается к обработчикам с `ReplayPresenter()` (есть у `BaseDocumentHandler`). Если команда пишет вне базы тенанта и сама управляет моментом коммита, обработчик объявляет `KeepsOwnCommandBoundary() bool`, возвращающий `true`. После самостоятельного коммита ответ не дополняется, сбой разрешения ссылок попадает в лог, и клиент получает ответ с FLS без ссылок, а не ошибку: иначе повтор клиента создал бы второй документ. Обработчики с `RequiresCommandIdempotency()` сохраняют обязательный ключ на уровне группы, включая собственные маршруты.

Handler не вызывает `CompleteIdempotency`: ответ буферизуется и фиксируется middleware/executor.

## Файловая карта

```path
internal/infrastructure/http/v1/router.go
internal/infrastructure/http/v1/route_helpers.go
internal/infrastructure/http/v1/middleware/idempotency.go
internal/application/command/executor.go
internal/infrastructure/storage/postgres/command_repository.go
internal/domain/service.go
internal/domain/catalog_eventlog.go
```
