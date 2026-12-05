# 008 — ревью Lead, цикл 1

Прочитаны целиком: разбор фильтра в `list_export.go` и `document.go`, фабрика `newNetworkOperationCoordinator` и тест `TestOptionalExecutionFacadesFailClosedWhenAbsent` (шпион транзакций, typed-nil через фабрику), `RecoverStuck`, DTO и OpenAPI `Payment`, Go и TS SDK, `buildFilterItems`, документация Merchant API.

Матрица Sol сверена с тестами. Критерии 1–11 доказаны или проверены ревью diff.

## Замечания
| # | Важность | Файл | Замечание |
|---|---|---|---|
| L1 | nit | `sdk/typescript/src/index.ts:27` | `eventKind: string`. В OpenAPI это перечисление `native_value \| contract_log \| internal_value`, а соседнее `canonicality` в том же интерфейсе — объединение литералов. Лучше то же объединение, чтобы компилятор ловил опечатки |

Блокеров и major нет.

## Инструменты (tooling_gap, исправил Lead до ревью)
Первый прогон gates: тесты outbox пропущены, тесты активации крипто упали. Им нужна база с миграциями платформы и крипто (`METAPUS_TEST_DATABASE_DSN`), а gates её не готовили. Исправлено:
- `cmd/integration-test` принимает аргументы `go test`: без них — весь набор, с ними — выбранные тесты на той же свежей базе. Unit-тест `TestIntegrationRunnerRunsTheWholeSuiteOrTheGivenArguments`; doc-комментарий команды.
- `bin/gates` запускает строки `integration` через `cmd/integration-test` и удаляет созданные базы `metapus_integration_*`/`metapus_migrations_*`.
Повторный прогон: 46 PASS, FAIL/SKIP нет. Строки `run` в `coverage-r1.txt` (86–116) — подготовка базы, её исполняет каждый интеграционный прогон gates, но не под покрытием.
