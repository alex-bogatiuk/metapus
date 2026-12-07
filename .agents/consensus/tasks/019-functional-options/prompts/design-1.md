# Задача 019, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/019-functional-options/spec.md`. Срез — механизм функциональных опций платформы: объявление опции базой или надстройкой, зависимости между опциями, хранение состояния у тенанта, API включения и запрет создавать объекты выключенной опции. Потребитель в плане — каскад опций «Автобизнеса» (`work_orders` в базе, `auto_service` и опции крупного СТО в надстройке). В этом срезе потребитель — тестовая конфигурация, фронтенд — следующий срез.

Контекст. Стадия MVP: клиентов нет, совместимость не держим, легаси удаляется сразу. `main` после коммита 982ba5d8. По решению пользователя точка замены «поиск номенклатуры» отложена до кроссов (у базы нет своего поиска; см. «Зачем» спецификации) — оцени и это решение, если не согласен.

Прочитай:
- план: `docs/automotive/architecture.md` (§2 таблица опций и «Три правила для опций», §6, §7 этап 1, §8.4);
- слои и надстройки: `docs/systems/configuration-layers.md` (в том числе раздел о точках замены, срез 018), `docs/systems/extension-api.md`;
- реестр и слои: `internal/infrastructure/http/v1/factory_registry.go`, `points.go` (образец объявления и проверок), `auto_registration.go` (`AutoCatalog`, `AutoDocument`, `Build`, `Configure`), `basis.go`, `auto_import.go` (~350, `service.Create`), `internal/configuration/configuration.go`, `stack.go`;
- сервисы: `internal/domain/service.go` (`CatalogService.Create`), `internal/domain/header_document_service.go` (`Create`), `internal/domain/repository.go` (`HookRegistry`);
- настройки и права: `docs/systems/settings-system.md`, `internal/infrastructure/http/v1/handlers/settings.go` (`RegisterRoutes`), `routes_system.go` (~214), `middleware/admin_security.go` (`SensitiveActionGuard`), `internal/domain/eventlog/types.go`;
- метаданные: `internal/metadata/registry.go` (`EntityDef`), `handlers/metadata.go`, `dto/metadata.go`; фронт навигации — `frontend/lib/navigation-access.ts` (для оценки, хватит ли срезу 020 того, что отдаёт этот срез);
- миграции: `db/migrations/README.md`, `db/migrations/00004_platform.sql` (`sys_settings`);
- тестовая обвязка: `cmd/scaffold/main_integration_test.go` (`serveDeclared`, `declaredModel`);
- SDK: `pkg/sdk/registry/registry.go`, `pkg/sdk/sdk.go`, `docs/sdk/CHANGELOG.md`;
- скилл `metapus-architecture` (`.agents/skills/metapus-architecture/SKILL.md`).

Оцени:
1. **Домен.** Что должна уметь функциональная опция ERP в этом месте: 1С (функциональные опции и константы, параметры ФО, `ПолучитьФункциональнуюОпцию`, зависимость видимости объектов и реквизитов), SAP (switch framework, business functions, activation is irreversible), Odoo (settings `res.config.settings`, groups `group_*` и модули). Правильны ли: значение по умолчанию без строки в БД, запрет только создания (изменение, проведение, чтение существующих разрешены), отказ вместо каскадного выключения, отсутствие опций у реквизитов и регистров в первом срезе. Чего не хватит каскаду «Автобизнеса» так, что придётся ломать API.
2. **Механизм.** Дескриптор и `DeclareOption` по образцу точек; проверки слоя и порядка зависимостей; опция у справочника и документа и хук создания в сервисе (порядок относительно `Configure` и хуков расширений); отказ черновика основания; действующее состояние; табличная блокировка записи против построчных или advisory-блокировки; чтение без кеша и без блокировки при создании.
3. **API и права.** `GET /options` любому пользователю тенанта, `PUT` — `system:admin` и step-up, коды ошибок, журнал событий. Хватит ли этого срезу фронтенда 020.
4. **Сквозные механизмы.** Полнота таблицы: загрузка из файла, проведение, ввод на основании, удаление помеченных, транзакции, многоарендность, сборка и контракты. Что упущено.
5. **Критерии и тесты.** Докажут ли они утверждения; реалистичны ли интеграционные тесты в `cmd/scaffold` (объявленные модели и маршруты опций со step-up) и в `storage/postgres`. Чего не хватает.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, ….
