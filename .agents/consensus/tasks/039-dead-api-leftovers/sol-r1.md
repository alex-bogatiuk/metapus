## Сделано

- Исправил `ST1011`: `TestDurationHasNoDefaultJSONForm` использует `WaitSeconds int64` для проверки числовых секунд.
- Удалил экспериментальный маркер из `internal/core/json/json.go`. Переписал тесты JSON и pgx на отказ при записи и чтении `time.Duration`.
- Снял JSON-теги с `NetworkPolicy`, `ExternalResourcePolicy` и `ExternalResourceCapabilities`. `TestNetworkPolicyIsNotAJSONModel` проверяет все три типа.
- Расширил архитектурную проверку и обновил документацию JSON и CHANGELOG 10.0.0.

**Запись отчёта заблокирована.** Песочница запретила запись в `sol-r1.md`, а запрос на повышение прав завершился `approval request failed`. Полный обновлённый отчёт сохранён во временном файле. [Обновлённый отчёт](/private/tmp/metapus-039-sol-r1.LGEHuw)

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| A1 | `./internal/metadata` · `TestEntityActionUIPublishesOnlyRenderedPlacements` | JSON содержит только `formToolbar` и `toolbarMenu`. Строгое чтение отклоняет `listRow`. |
| A2 | `go run ./cmd/http-contracts -check` | TypeScript и Zod совпадают с Go во всех четырёх конфигурациях. `MetadataEntityActionUI` содержит два размещения. |
| B1 | `./internal/domain/posting` · `TestTypedRefRecorderRule`, `TestPostRequiresStoredState` | Для черновика записываются движения. При перепроведении прежние движения сторнируются. Версия берётся из сохранённого состояния. |
| B2 | `./internal/infrastructure/http/v1` · `TestTypedRefRecorderRuleStored/unsaved_line`, `TestTypedRefInvalidMovementHTTP/{empty_target,forbidden_target}` | `f.svc.Post` отклоняет подменённую цель с `pair_register.target`. В базе сохраняются исходная цель и `Posted=false`. HTTP возвращает 400 с `pair_register.target` для пустой и запрещённой целей. |
| C1 | `./internal/core/entity` · `TestAttributesScanPreservesNumbers` | `Scan` строки и байтов возвращает точный `json.Number`, `Value` сохраняет все цифры. `nil`, `""` и `[]byte{}` очищают карту, после чего `Value` возвращает `nil`. |
| D1 | `./internal/core/json` · `TestDurationHasNoDefaultJSONForm` | Запись и чтение `time.Duration` дают `no default representation`. `WaitSeconds int64` проходит как число `90`. Поле с `json:"-"` пропускается в обе стороны. |
| D2 | `./internal/infrastructure/storage/postgres` · `TestRegisterJSONCodecsUsesProductV2Semantics`, `TestConnectTenantBindsTheTenantDatabase` | Кодек pgx и подключение тенанта записывают `waitSeconds` числом `2` и читают `int64(2)`. Оба пути отклоняют запись и чтение `time.Duration`. |
| D3 | `./internal/architecture` · `TestDurationFieldsStayOutOfJSON/{main_module,duration_field_fixture}` | Фикстура проверяет диагностику с файлом и полем для прямой и встроенной длительности, указателей, срезов, массивов, ключей и значений map, аргументов generic. Проверяет исключения для `json:"-"`, неэкспортируемых полей, структур без JSON-тегов, `func` и `chan`. |
| D4 | `./internal/architecture` · `TestDurationFieldsStayOutOfJSON/{main_module,forbidden_option_fixture}` | Основной модуль проходит запрет обоих маркеров. Фикстура выдаёт файл и строку для каждого из них. |
| D5 | `./configurations/crypto/domain/crypto` · `TestNetworkPolicyIsNotAJSONModel` | У всех трёх моделей сняты JSON-теги. `Marshal` каждой модели с ненулевой длительностью возвращает `no default representation`. |

## Проверки

- Сборка, `vet` с тегом `integration` и без него, архитектурные и целевые Go-тесты, проверка HTTP-контрактов — прошли.
- Целевой lint и `golangci-lint run --new-from-rev=HEAD ./...` — **0 замечаний**.
- PostgreSQL — прошли 24 теста `TestTypedRef`, `TestConnectTenantBindsTheTenantDatabase` и 6 тестов `TestRPCManagement`.
- TypeScript, ESLint, 273 фронтенд-теста, `SKIP_FRONTEND_BUILD=1 make check-configurations` и `git diff --check` — прошли.

## Отступления

- По реализации нет. Обновлённый отчёт сохранён во временном файле из-за ограничения на запись в `.agents`.

## Вопросы к архитекторам

- Нет.