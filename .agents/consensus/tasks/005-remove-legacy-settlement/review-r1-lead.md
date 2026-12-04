# 005 — ревью Lead, цикл 1 (до чтения Neon)

Прочитано: diff `engine.go`, `routes_documents.go`, `register_repo/base.go`, `pkg/sdk/{posting,registers,sdk}.go`, `stack_test.go`; новые тесты `engine_test.go`, `routes_documents_test.go`, `TestPlatformMigrationsHaveNoAccumulationRegisters`; документы `db/migrations/README.md`, `docs/sdk/{README,CHANGELOG}.md`, `docs/howto/new-document.md`. `grep` по репозиторию (без `.agents`): из удалённых имён остался только `posting.LineCounter` в CHANGELOG (запись об удалении). Gates r1 зелёные, интеграционные — 208 PASS по двум строкам.

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestFreshSchemaHasNoLegacySettlementRegister` | да (по отчёту Sol; проверено наличие в `history_integration_test.go`) |
| 2 | `TestRunAllFreshCryptoLifecycleSchema`, `TestExpectedSchemaVersionMatchesPlatformMigrations`, `TestEmbeddedMigrationsAreConsistent` | да; последние два — через новый файл `unit` gates |
| 3 | `TestNewEngineHasNoBuiltInRegisters` | да: пустые `visitors`/`recorders` после `NewEngine(nil)`; полный цикл с фейковым регистром и без |
| 4 | `TestDocumentRoutesBuildTheDefaultEngine` | да |
| 5 | интеграционные `trade`, `automotive` | да |
| 6 | `TestCompatible`, `TestAnAddOnRunsOnlyOnACompatibleBase` (новые случаи), проверки конфигураций | да |
| 7 | `TestPlatformMigrationsHaveNoAccumulationRegisters` | да; Sol проверил падение на копии `HEAD` |

## Отступление Sol
Файлы скилла `.agents/skills/metapus-architecture/` песочница Sol не дала записать. Lead обновил `SKILL.md` (пункт «Миграции») и `references/boundaries.md` (пункт 4 о версиях SDK, правила миграций) сам, в тех же формулировках, что в `db/migrations/README.md`.

## Покрытие
9 изменённых строк с операторами, все покрыты.

## Замечания
Нет.
