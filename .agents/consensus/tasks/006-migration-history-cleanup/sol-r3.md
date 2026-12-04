# 006 — цикл 3: правки по review-r2 (запись Lead)

Ход Sol (`bin/sol $T 3 prompts/rework-2.md`) прервался лимитом Codex до отчёта. Правки к этому моменту были в рабочем дереве. Пользователь разрешил Lead довести цикл сам. Lead прочитал правки, доделывать не пришлось. Отчёт пишет Lead.

| Замечание | Изменение | Тест |
|---|---|---|
| A2-N1 | `goose.WithDisableGlobalRegistry(true)` в `tenantSource.provider` и `RunMeta` | `TestRunAllProvidersUseOnlyTheirSQLSources` (`runner_test.go`). Дочерний процесс тестового бинарника регистрирует NoTx Go-миграцию. Провайдер по умолчанию её видит, провайдер слоя — нет. |
| A2-N2 | без изменений кода | `TestRunRefusesToContinueAfterLosingItsSession`. `pg_terminate_backend` убивает сессию мигратора, после чего пул дважды отвечает «tenant migration session was lost». Новый `Run` берёт ключ и проходит. |
| A2-N3 | `isSingleAlterTableAction`: в исключении ровно одно действие, оператор закрыт `;` на той же строке, скобки и кавычки учтены | `TestTransitionalDDLChecksAlterTableAcrossHistories`, 10 случаев. Среди них `, ADD COLUMN` после `CHECK` (отказ), составной `FOREIGN KEY (a, b)` (допуск), незакрытый оператор (отказ). |
| A2-N4 | `db/migrations/README.md` и комментарий `openTenantDB`: прямое подключение или PgBouncer session pooling | — |

Gates r3 зелёные. Интеграционные тесты: 237 PASS в 10 строках, FAIL и SKIP нет.
