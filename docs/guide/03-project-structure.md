# 03. Структура проекта

> **TL;DR:** Основные блоки: `cmd/` (точки входа), `internal/` (платформа), `configurations/` (базовые конфигурации и надстройки), `pkg/` (публичный API платформы `pkg/sdk`), `db/` (миграции трёх историй) и `frontend/` (Next.js приложение).

> **Тип:** Reference
> **Аудитория:** Developer
> **Связанные:** [02-architecture.md](02-architecture.md), [04-request-lifecycle.md](04-request-lifecycle.md)

---

## 1. Верхний уровень

| Директория / Файл | Назначение |
|-------------------|------------|
| `cmd/` | Точки входа (main). Сборка зависимостей. |
| `configs/` | Каталог зарезервирован; конфигурация читается из ENV. Локальные файлы создают `scripts/dev/`, шаблоны Compose находятся в `single-tenant-deployment/`. |
| `db/` | SQL-миграции метабазы, платформы, конфигураций и расширений. |
| `internal/` | Платформа: механизмы без бизнес-логики. Ограничен для внешнего импорта. |
| `configurations/` | Базовые конфигурации (`trade`, `crypto`) и надстройки (`automotive`). Берут из платформы только `pkg/sdk` ([слои приложения](../systems/configuration-layers.md)). |
| `extensions/` | Клиентские модули внедрения, регистрируются в `extensions/register.go`. |
| `pkg/` | `pkg/logger` и публичный API платформы `pkg/sdk` ([описание](../sdk/README.md)). Нумератор: контракты в `internal/core/numerator`, реализация в `internal/infrastructure/numerator`. |
| `frontend/` | Next.js приложение. |

## 2. Разбор `cmd/`

| Подкаталог | Зачем нужен |
|------------|-------------|
| `server/`, `worker/`, `tenant/`, `seed/` | Платформа без конфигурации: HTTP API, воркер (outbox, автоматизации, курсы), управление тенантами, демо-данные. |
| `<конфигурация>-server`, `-worker`, `-tenant`, `-seed` | То же для конфигурации (`crypto-*`, `trade-*`, `automotive-*`): тонкий `main`, который вызывает `launch.Server/Worker/Tenant/Seed` из `pkg/sdk/launch`. Крипто-воркер ведёт ingestion, подписание, AML и webhooks. |
| Служебные | `integration-test`, `http-contracts`, `scaffold`, `pdf-renderer`, команды AML и стенда. |

## 3. Разбор `db/`

| Подкаталог | Зачем нужен |
|------------|-------------|
| `meta/` | Схема мастер-БД для управления тенантами. |
| `migrations/` | Миграции платформы (goose) для каждой БД тенанта. |
| `configuration/<имя>/` | Миграции конфигурации, своя история на каждую базу и надстройку. |
| `extensions/` | Миграции клиентских расширений (версии 10000+). |
| `backup/` | Скрипты резервного копирования и восстановления. |

Начальные данные заводят команды `seed` и `<конфигурация>-seed`, а не SQL-файлы.

## 4. Разбор `internal/`

| Подкаталог | Слой | Зачем нужен |
|------------|------|-------------|
| `core/` | Core | `BaseEntity`, `AppError`, структуры Multi-tenancy, типы данных. |
| `domain/` | Domain | Бизнес-логика. Папки: `catalogs/`, `documents/`, `registers/`, `reports/`, `posting/`. |
| `application/` | Application | Сценарии платформы и их порты: `automation`, `command`, `exchangerateapp`, `integrationapp`, `readaccess`. |
| `platform/` | Contracts | Контракты фабрик и расширений. |
| `metadata/` | Metadata | Инспектор структур и реестр метаданных. |
| `platformcontent/`| Content | Общие сущности платформы: валюты, контрагенты, организации, договоры, интеграции, курсы. |
| `configuration/` | Contracts | Контракт конфигурации и стек база + надстройка; `none` (только платформа) и `configurationtest`. |
| `bootstrap/` | Composition Root | Сборка и запуск server, worker, tenant и seed. |
| `infrastructure/`| Infra | Реализация БД (`storage/postgres/`), `http/v1/` (роутер, хэндлеры), `cache/`. |
| `architecture/` | Tests | Архитектурные тесты границ слоёв и конфигураций. |

Внутри `configurations/<имя>/` те же слои: `domain/`, `application/`, `infrastructure/`, а точка сборки — `content/`.

## 5. Фронтенд (`frontend/`)

| Подкаталог | Зачем нужен |
|------------|-------------|
| `app/` | Next.js App Router (страницы, layout). |
| `configuration/<имя>/` | Код и страницы конфигурации; платформенный код их не импортирует. |
| `components/` | Reusable UI компоненты (shadcn/ui + кастомные). |
| `lib/` | Утилиты, клиенты API, `settings-registry`. |
| `hooks/` | React hooks (state, api fetch). |
| `stores/` | Zustand stores (Auth, Tabs). |

---

## Связанные документы
- [02-architecture.md](02-architecture.md) — почему код разбит именно на эти `internal/` папки.
- [Слои приложения](../systems/configuration-layers.md) — платформа, базовая конфигурация, надстройка.
- [04-request-lifecycle.md](04-request-lifecycle.md) — как файлы взаимодействуют при HTTP-запросе.
