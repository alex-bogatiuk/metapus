# 006 — ревью, цикл 2

Gates: зелёные (`gates-r2.log`) · Интеграционные: 235 PASS в 10 строках, FAIL/SKIP нет · Покрытие: `coverage-r2.txt` (12 строк, защитные ветки) · Diff: `diff-r2.patch` (дельта: `diff-r2-delta.patch`) · Ревью Lead: `review-r2-lead.md` · Astra: `astra-review-2.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1–4, 6–9, 11–13 | как в цикле 1 | да |
| 5 | `TestRunMarksAConfigurationWithoutMigrations`, `TestRunRefusesASecondAddOnInstalledConcurrently` | да для SQL-источников; зависание при глобально зарегистрированной Go-миграции не исключено (A2-N1), запрет переподключения не доказан тестом (A2-N2) |
| 10 | `TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL`, `TestTransitionalDDLChecksAlterTableAcrossHistories` | частично: составной `ALTER … ADD CONSTRAINT …, ADD COLUMN` проходит (A2-N3) |

Замечания цикла 1 закрыты все (сверка в `review-r2-lead.md`, Astra подтверждает).

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| A2-N1 | astra | major | executor_error | `migration/runner.go:233` | goose `NewProvider` подмешивает Go-миграции глобального реестра; нетранзакционную Go-миграцию он выполняет через `*sql.DB` — при `MaxOpenConns(1)` и удержанном соединении зависание под блокировкой | принято: проверено чтением goose v3.27.0 (`provider.go:105` — `registeredGoMigrations`, `provider_run.go` `runIndividually`, ветка `TypeGo` через `p.db`); Go-миграций в репозитории нет, поэтому `WithDisableGlobalRegistry(true)` |
| A2-N2 | astra | minor | tooling_gap | `migration/runner.go:329` | ветка «session was lost» не покрыта: тест гонки зелёный и без запрета переподключения | принято |
| A2-N3 | astra | minor | tooling_gap | `migration/crypto_contract_test.go:221` | исключение для межмодульного ограничения смотрит только начало строки | принято |
| A2-N4 | astra | minor | spec_gap | `db/migrations/README.md:84` | сессионная блокировка требует одного backend: PgBouncer в transaction pooling её ломает | принято |

## Итог
На доработку: A2-N1, A2-N2, A2-N3, A2-N4 · Новых замечаний Lead нет · Статус: rework (цикл 3 — последний по регламенту)
