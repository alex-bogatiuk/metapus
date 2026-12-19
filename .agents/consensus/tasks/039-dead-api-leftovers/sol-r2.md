## Сделано

- **N1** — JSON-контекст создаёт только тег, отличный от `json:"-"`. Подтест `JSON_tags` проверяет оба случая.
- **N2** — обход передаёт JSON-контекст вложенным анонимным структурам через контейнеры и аргументы generic. `nested_structs` проверяет, что `json:"-"` снимает контекст и каждое нарушение сообщается один раз.
- **N3** — поиск маркеров перешёл на AST. `forbidden_option_fixture` проверяет все вхождения с точными строками и пропуск комментария.
- **N4** — обход учитывает все алиасы `time` после `_ "time"` и проверяет встроенные неэкспортируемые generic-поля. Это покрывает `time_imports_and_embedding`. `main_module` требует ненулевое число проверенных файлов.
- **N5** — уточнил обе записи CHANGELOG 10.0.0. Формулировки сверены с SDK и тестами C1, D1 и D2.

Песочница заблокировала запись в `.agents/consensus/tasks/039-dead-api-leftovers/sol-r2.md`. Запрос на повышение прав завершился `approval request failed`. Полный отчёт сохранён во временном файле. [sol-r2.md](/private/tmp/metapus-039-r2-report.2r1e1o/sol-r2.md)

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| A1 | `./internal/metadata` · `TestEntityActionUIPublishesOnlyRenderedPlacements` | JSON содержит два поддерживаемых размещения. Строгое чтение отклоняет `listRow`. |
| A2 | `go run ./cmd/http-contracts -check` | TypeScript и Zod совпадают с Go во всех четырёх конфигурациях. |
| B1 | `./internal/domain/posting` · `TestTypedRefRecorderRule`, `TestPostRequiresStoredState` | Черновик проводится. При перепроведении прежние движения сторнируются. Версия берётся из сохранённого состояния. |
| B2 | `./internal/infrastructure/http/v1` · `TestTypedRefRecorderRuleStored/unsaved_line`, `TestTypedRefInvalidMovementHTTP/{empty_target,forbidden_target}` | Подменённая цель отклоняется с `pair_register.target`. В базе сохраняются исходная цель и `Posted=false`. Для пустой и запрещённой целей HTTP возвращает 400 с тем же полем ошибки. |
| C1 | `./internal/core/entity` · `TestAttributesScanPreservesNumbers` | Строка и байты сохраняют точность `json.Number` при чтении и записи. `nil`, `""` и `[]byte{}` очищают карту. |
| D1 | `./internal/core/json` · `TestDurationHasNoDefaultJSONForm` | Запись и чтение `time.Duration` дают ошибку. `WaitSeconds int64` проходит в обе стороны. Поле с `json:"-"` пропускается. |
| D2 | `./internal/infrastructure/storage/postgres` · `TestRegisterJSONCodecsUsesProductV2Semantics`, `TestConnectTenantBindsTheTenantDatabase` | Кодек pgx и подключение тенанта записывают и читают `waitSeconds` числом `2`. Оба пути отклоняют запись и чтение `time.Duration`. |
| D3 | `./internal/architecture` · `TestDurationFieldsStayOutOfJSON/{main_module,duration_field_fixture,JSON_tags,nested_structs,time_imports_and_embedding}` | Основной модуль проверяет хотя бы один файл. Фикстуры сверяют файл и поле для длительностей в указателях, срезах, массивах, map и generic, включая анонимные структуры. Проверяются сброс контекста, одиночный активный тег, алиасы и отсутствие дублей. |
| D4 | `./internal/architecture` · `TestDurationFieldsStayOutOfJSON/{main_module,forbidden_option_fixture}` | Основной модуль проходит запрет обоих маркеров. Фикстура проверяет точные строки всех повторных вхождений и пропуск комментария, строки и более длинного имени. |
| D5 | `./configurations/crypto/domain/crypto` · `TestNetworkPolicyIsNotAJSONModel` | У всех трёх моделей сняты JSON-теги. `Marshal` каждой модели с ненулевой длительностью возвращает ошибку. |

## Проверки

- Сборка, `vet` с тегом `integration` и без него, архитектурные и целевые Go-тесты — прошли.
- Целевой lint, lint архитектурных тестов и `golangci-lint run --new-from-rev=HEAD ./...` — **0 замечаний**.
- `go run ./cmd/http-contracts -check` и `git diff --check` — прошли.
- PostgreSQL — прошли 24 теста `TestTypedRef`, `TestConnectTenantBindsTheTenantDatabase` и 6 тестов `TestRPCManagement`.

## Отступления

- По реализации нет. Запись отчёта в папку задачи заблокирована правами песочницы.

## Вопросы к архитекторам

- Нет.