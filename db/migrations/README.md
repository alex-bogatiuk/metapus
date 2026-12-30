# Metapus Database Migrations

> SQL-миграции tenant-баз данных: платформенные — в этом каталоге, миграции конфигураций — в `db/configuration/<имя>/` (криптопроцессинг: [`db/configuration/crypto/`](../configuration/crypto/)), миграции модулей расширений — в [`db/extensions/<модуль>/`](../extensions/README.md). Управляются [goose](https://github.com/pressly/goose).

---

## Истории версий

Все миграции встроены в бинарники (`dbassets`). У каждого источника миграций tenant-базы своя история goose и своя нумерация.

| Источник | Каталог | История goose | Нумерация |
|----------|---------|---------------|-----------|
| Платформа | `db/migrations/` | `goose_db_version_platform` | `00001…` |
| Базовая конфигурация | `db/configuration/<база>/` | `goose_db_version_<база>` | `00001…`, ниже `10000` |
| Надстройка | `db/configuration/<надстройка>/` | `goose_db_version_<надстройка>` | `00001…`, ниже `10000` |
| Модули расширений | `db/extensions/<модуль>/` | `goose_db_version_extensions` | `10000+`, общая для всех модулей |

`migration.Run` применяет миграции в порядке «платформа → база → надстройка → расширения» (`migration.WithConfiguration`, `migration.WithAddOn`). Затем он синхронизирует права и [роли конфигурации](../../docs/systems/auth-security.md#роли-конфигурации) и сверяет таблицы декларативных регистров с их объявлениями. Процессы получают все опции из `configuration.MigrationOptions(cfg, extensions...)`.

- **Тенант принадлежит одной базовой конфигурации навсегда.** Её имя записано в метабазе (`tenants.configuration`), а в tenant-базе есть таблица её истории. Надстройку можно подключить к тенанту её базы, после чего её имя хранится в `tenants.addon`. База или надстройка без файлов миграций создаёт именную историю с версией 0. `migration.Run` отвергает tenant-базу с чужой историей.
- **Версии схемы.** `tenants.schema_version` хранит версию платформы (`version.ExpectedSchemaVersion`). `tenants.configuration_schema_version` и `tenants.addon_schema_version` хранят версии базы и надстройки (`configuration.ExpectedSchema`).

### Мета-база

У мета-базы свои истории. `<конфигурация>-tenant init-meta` применяет сначала миграции платформы, потом миграции слоёв своей конфигурации (`migration.RunMeta`).

| Источник | Каталог | История goose |
|----------|---------|---------------|
| Платформа: реестр тенантов | [`db/meta/`](../meta/00001_tenants.sql) | `goose_db_version` |
| Платформа — последний контакт агента | [`00002_equipment_contacts.sql`](../meta/00002_equipment_contacts.sql) | `goose_db_version` |
| База или надстройка (необязательно) | `db/configuration/<имя>/meta/` | `goose_db_version_<имя>` |

- **Что сюда класть.** Только то, что процесс ищет, пока не знает тенанта: например, владельца API-ключа или публичной ссылки. Остальное хранится в базе тенанта. Конфигурация отдаёт эти миграции методом `MetaMigrations()` (`configuration.MetaMigrator`). Сейчас такие таблицы есть только у [крипто](../configuration/crypto/meta/00001_tenant_lookup.sql).
- **Контакт агента.** Для сигналов доступности [Metapus Agent](../../docs/equipment/architecture.md) метабаза хранит только ID тенанта и установки, время последнего контакта и версию агента. Это позволяет обновлять время связи без открытия пула тенанта.
- **Одна мета-база на несколько конфигураций.** Чужие истории в ней допустимы. `init-meta` выполняет команда каждой конфигурации, порядок не важен.
- **Проверка при старте.** Сервер и воркер сверяют версии платформы и своих слоёв (`migration.CheckMeta`) и не запускаются, если они отличаются.
- **Роли.** После `init-meta` заново примените `worker-role-meta.sql` и `approval-signer-role-meta.sql`: они выдают роли воркера чтение историй.

### Правила

- **Платформенные миграции описывают общую схему.** Они не называют таблицы конфигураций и не создают таблицы регистров накопления. Оба правила проверяет `internal/architecture`.
- **До первого production-релиза** итоговая схема каждого слоя описывается в исходных миграциях этого слоя. Правьте миграцию, которая владеет таблицей, или удаляйте файл, если все его объекты больше не нужны. Проверяйте миграции на новой БД и пересоздавайте базы разработчиков после изменения уже применённых файлов.
- **Конфигурация строится поверх платформы.** Её миграции могут ссылаться на таблицы платформы и добавлять к ним внешние ключи и `CHECK`-ограничения своих правил (например, список провайдеров интеграций в `00001` крипто). Версии базы и надстройки идут подряд от `00001` до номера ниже `10000`. Проверяет `configurationtest.Check`.
- **Ссылочный реквизит надстройки.** В таблице надстройки объявляйте nullable-колонку с `REFERENCES <таблица цели>(id)` и действием по умолчанию `NO ACTION`. Добавляйте частичный индекс на эту колонку с условием `WHERE <колонка> IS NOT NULL`.
- **Модули расширений применяются к тенанту любой конфигурации.** `cmd/scaffold` выбирает следующую свободную версию `10000+` по всем модулям. Модули добавляются в любом порядке, поэтому их история допускает версии не по порядку.

---

## Состав tenant-миграций

| Файл | Домен |
|------|-------|
| `00001_core.sql` | Расширения, общие функции, outbox, idempotency, audit, sequences, event log |
| `00002_auth.sql` | Пользователи, роли, права платформы и их seed, сессии, MFA, RLS/FLS/CEL. Права зарегистрированных сущностей создаёт `migration.SyncPermissions` после миграций |
| `00003_catalogs.sql` | Валюты, организации, контрагенты, договоры |
| `00004_platform.sql` | Настройки платформы и конфигурации, сервисные и интеграционные аккаунты (провайдер — идентификатор каталога, список задаёт конфигурация), курсы валют (источники, соответствия, котировки, состояние загрузки), автоматизация, уведомления, варианты отчётов, list views, worker jobs |
| `00005_accumulation_registers.sql` | Общие функции триггеров декларативных регистров накопления: `sys_accumulation_balances` ведёт остатки, `sys_accumulation_movements_immutable` запрещает UPDATE движений; `sys_accumulation_monthly_dirty` отмечает месяц, с которого устарели месячные итоги |
| `00006_period_lock.sql` | `sys_period_locks`: даты запрета изменения документов (общая и по организациям) |
| `00007_document_status_history.sql` | `sys_document_status_history`: история статусов документов со статусной моделью |
| `00008_sequence_boundaries.sql` | `sys_sequence_boundaries`: границы последовательностей документов (перепроведение закрытий периода) |
| `00009_idempotency_archive_index.sql` | Частичный индекс для архивации завершённых команд в `sys_idempotency` |
| `00010_functional_options.sql` | Значения функциональных опций тенанта в `sys_functional_options` |
| `00011_operations.sql` | Фоновые операции, их ошибки и временные файлы (`sys_operations`, `sys_temporary_files`) |
| `00012_print_templates.sql` | `sys_print_templates`: собственные шаблоны печатных форм тенанта |
| `00013_attachments.sql` | `sys_attachments`, `sys_attachment_chunks`: файлы справочников и документов |
| [`00014_equipment.sql`](00014_equipment.sql) | Рабочие места, назначения, сопряжение, установки агента, устройства, задания, попытки и история переходов |
| `configuration/crypto/00001_crypto_core.sql` | Сети, токены, кошельки, инвойсы, платежи, payment links, watcher, наблюдения, funding, wallet pool, вебхуки мерчантов, финансовые регистры; права и FLS криптосущностей; провайдеры интеграций конфигурации |
| `configuration/crypto/00002_crypto_outbound.sql` | Выводы, sweep, treasury, signing, approvals и signing jobs, native funding, аренда ресурсов, сверка и инциденты |
| `configuration/crypto/00003_crypto_aml.sql` | AML |
| `configuration/crypto/00004_crypto_custody.sql` | Custody-учёт: identity, receipts и suspense, реестр признания, сетевые комиссии, expected routing |
| `configuration/trade/00001_trade_catalogs.sql` | «Торговля и сервис»: ставки НДС (с семью начальными), номенклатура, склады и состояния заказов покупателей (с шестью начальными) |
| `configuration/trade/00002_trade_stock.sql` | «Торговля и сервис»: заказы покупателей, история их состояний, приходные накладные и декларативные регистры «Запасы» (по организациям, с резервами), «Заказы покупателей» на общих триггерах платформы |
| `configuration/trade/00003_trade_goods_issue.sql` | «Торговля и сервис»: расходные накладные (по заказу и без) |
| `configuration/trade/00004_trade_prices.sql` | «Торговля и сервис»: установка цен и регистр сведений «Цены номенклатуры» |
| `configuration/trade/00005_trade_cost.sql` | «Торговля и сервис»: регистры «Закупки», «Продажи», «Себестоимость запасов» и документ «Закрытие месяца» |

Таблица целиком, с колонками, ограничениями, индексами и комментариями, объявлена в миграции своего домена. Функция и триггер, связывающие таблицу с более поздним доменом, объявлены в этом более позднем домене; там же внешний ключ на его таблицу и проверка его правил (например, список провайдеров интеграций в `00001` крипто) добавляются однострочным `ALTER TABLE ... ADD CONSTRAINT ... FOREIGN KEY|CHECK`. В каждом файле Up и Down выполняются одним goose statement: функции, затем таблицы, внешние ключи между доменами, представления, триггеры и seed. Down откатывает только свой домен и отказывает, если в нём есть записанные финансовые или AML-доказательства.

## Правила написания миграций

### 1. Формат файла

```sql
-- +goose Up
CREATE TABLE cat_new_entity (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
    -- ... columns ...
    deletion_mark BOOLEAN NOT NULL DEFAULT FALSE
);

-- +goose Down
DROP TABLE cat_new_entity;
```

Для сериализации DDL каждая миграция начинает Up и Down с transaction-scoped lock:

```sql
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
```

PostgreSQL освобождает блокировку SQL-миграции при commit или rollback.
`migration.Run` держит сессионную блокировку с тем же ключом от проверки историй до
завершения всех шагов. Goose и остальные шаги используют это же соединение.
DSN мигратора должен сохранять один серверный процесс PostgreSQL на весь
`migration.Run`. Используйте прямое подключение или PgBouncer в режиме
session pooling. Режим transaction pooling для мигратора не подходит.

### 2. Служебные столбцы и тип таблицы

Mutable catalog/document/configuration tables содержат `version`,
`deletion_mark`, `created_at`, `updated_at` и триггер `updated_at`. Application update выполняется с optimistic lock по `version`.

Удалённый объект — это `deletion_mark`. Условие «только живые» пишется
`NOT deletion_mark`, в том числе в частичных индексах. Таблица без пометки, из
которой строки убирают, а историю хранят, получает свой столбец с понятным
именем, например `removed_at`.

Столбцы `_txid` и `_deleted_at` не добавляйте (проверяет `internal/architecture`):
первый никто не читал, второй повторял `deletion_mark` или не заполнялся вовсе.
Столбец и индекс для обмена данными выбирайте вместе с запросом обмена.

Append-only event, movement и delivery audit tables не получают искусственный
soft delete: их контракт — immutable rows и reversal/compensating records.
Перестраиваемые projections/balances обходятся без служебных столбцов, если source register
однозначно восстанавливает их.

Служебное состояние (auth sessions/refresh tokens, MFA enrollment, signing
authorizations, nonce reservations, worker leases) использует собственные
условные переходы, версии полномочий, сроки действия и retention. Полный набор
столбцов к нему автоматически не добавляется. В криптографических артефактах нельзя
подменять отзыв разрешения или завершение settlement через soft delete.

В tenant DB `tenant_id` сохранён ровно в двух защитных контрактах:
`reg_crypto_signing_authorizations` связывает неизменяемое разрешение подписи
с конкретным tenant, а `auth_step_up_confirmations` связывает подтверждение
с tenant, пользователем, сессией и действием. Эти поля предотвращают перенос
авторизации между базами и не используются как замена Database-per-Tenant.
Fresh-schema integration test проверяет обе обязательные колонки и неизменяемость
signing identity. Meta DB имеет собственные tenant-ссылки по своему назначению.

### 3. Именование таблиц

| Тип | Префикс | Пример |
|-----|---------|--------|
| Справочник | `cat_` | `cat_contractors`, `cat_items` |
| Документ | `doc_` | `doc_crypto_invoices` |
| Регистр | `reg_` | `reg_crypto_balance_movements` |
| Системная | `sys_` | `sys_sequences` |
| Auth/RBAC/RLS/FLS/CEL/MFA | `auth_` | `auth_users`, `auth_security_profiles`, `auth_user_mfa_totp` |
| Табличная часть | `<шапка>__<ключ>` | `doc_crypto_sweeps__lines` |

Разделитель `__` зарезервирован для физических табличных частей. Имя шапки
берётся из `entity.Definition.Table`, ключ части задаётся явно в
`entity.Definition.Parts` и не выводится из имени поля Go или JSON. Слова в
имени шапки и в ключе разделяются одним `_`, полное имя не длиннее 63 байт.
Таблица части имеет `document_id UUID NOT NULL` с внешним ключом на `id` шапки.
Коллекции модели без своей таблицы перечисляются в `DerivedParts`; регистрация
метаданных отказывает, если коллекция не объявлена ни там, ни там.
Integration-тест `TestDeclaredTablePartsMatchSchema` сверяет объявления со схемой.

Preferences хранятся в `sys_user_preferences`. Все новые UUID defaults используют
`gen_random_uuid_v7()` (helper установлен отдельно в tenant и meta DB и работает
на PostgreSQL 16/17). Go `id.New()` также генерирует только UUIDv7: отказ источника
случайности прекращает выделение ID, без fallback на UUIDv4. Фиксированные seed IDs
не регенерируются. До production изменения вносятся в исходные миграции и
проверяются на отдельных свежих БД; пользовательские базы автоматически не пересоздаются.

### 4. `NO TRANSACTION` для индексов CONCURRENTLY

```sql
-- +goose Up
-- +goose NO TRANSACTION
CREATE INDEX CONCURRENTLY idx_cat_items_code ON cat_items (code);

-- +goose Down
-- +goose NO TRANSACTION
DROP INDEX CONCURRENTLY idx_cat_items_code;
```

> ⚠️ `CREATE INDEX CONCURRENTLY` нельзя выполнять внутри транзакции. Goose поддерживает `-- +goose NO TRANSACTION` для таких миграций.

### 5. Baseline до и после production

До первого production-релиза итоговая схема платформы, конфигураций, надстроек и расширений описывается в миграциях, которые владеют таблицами. Переходные `ALTER`, `UPDATE` и backfill исключаются. Миграции проходят цикл `Up → Down → Up` на свежей базе. Базы разработчиков пересоздаются.

При первом production-релизе выполните следующие шаги.

1. Поставьте релизный тег платформы и тег `sdk/vX.Y.Z`.
2. Зафиксируйте baseline, максимальную опубликованную версию каждой истории миграций.
3. Добавьте тест, который сверяет SHA-256 опубликованных файлов. Goose не проверяет контрольные суммы.
4. Ограничьте запрет переходного DDL в `TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL` файлами с версией не выше baseline соответствующей истории. Разрешите forward-only `ALTER` и `DROP` в новых миграциях выше baseline.
5. Перейдите к обязательной пометке `// Deprecated:` как минимум на одну минорную версию SDK перед удалением API. [Правила SDK](../../docs/sdk/README.md#версионирование)

После первого production-релиза опубликованные файлы каждой истории неизменяемы. Изменения схемы вносятся новыми forward-only миграциями.

### 6. Строгий DDL

`Up` использует строгий DDL без `IF NOT EXISTS`: частично применённая или
загрязнённая schema должна завершить migration ошибкой, а не маскировать drift.
`ON CONFLICT` допустим только для явно идемпотентного catalog seed с проверенным
business key. Extensions могут использовать `IF NOT EXISTS`, поскольку ими
управляет уровень PostgreSQL, а не tenant schema.

Core migrations не создают пользователей и не содержат credentials. Первичный
администратор создаётся явным запуском команды сида конфигурации (`cmd/seed`,
`cmd/crypto-seed`; в образе `/bin/seed`) с `ADMIN_PASSWORD` или
`ADMIN_PASSWORD_FILE`; пустой secret считается ошибкой. С `SEED_DEMO_DATA=true`
платформа добавляет свои демо-данные, затем конфигурация — свои
(`Configuration.Seed`).

---

## Как применить миграции

### Из CLI (dev/ops)

Команда тенантов своя у каждой конфигурации: `cmd/tenant` работает с пустой конфигурацией, `cmd/crypto-tenant` — с крипто. В Docker-образе `/bin/tenant` — это крипто-версия.

```bash
# Мета-база: реестр тенантов и таблицы этой конфигурации (идемпотентно)
go run ./cmd/crypto-tenant init-meta

# Все тенанты этой конфигурации; тенанты других конфигураций пропускаются
go run ./cmd/crypto-tenant migrate --all

# Конкретный тенант
go run ./cmd/crypto-tenant migrate --id <tenant-uuid>
```

Миграции запускаются оператором после остановки server и worker. Команда обрабатывает активные и приостановленные tenant-БД и возвращает ненулевой код, если хотя бы одна операция завершилась ошибкой.

### Внутренний runner

```go
import "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"

result, err := migration.Run(dsn, configuration.MigrationOptions(cfg, extensions.Register)...)
// result.Schema — слои приложения и версии их миграций
```

Runner используется tenant CLI и provisioning-контуром. HTTP-endpoint и UI-действия для запуска миграций намеренно отсутствуют.

---

## Связанные документы

- [naming-conventions.md](../../docs/reference/naming-conventions.md) — правила именования
- [development-rules.md](../../docs/reference/development-rules.md) — правила разработки
- [operational-modes.md](../../docs/systems/operational-modes.md) — процедура развёртывания и обновления

## Составные ссылки

Для поля `db:"target"` создайте `target_type TEXT`, `target_id UUID` и `CHECK ((target_type IS NULL) = (target_id IS NULL))` в таблице справочника, документа или части. Для измерения регистра обе колонки обязательны (`NOT NULL`). Внешнего ключа нет. Имена с суффиксами должны быть уникальны в таблице и занимать до 63 байт каждое.
