# 005 — ревью, цикл 1

Gates: зелёные · Интеграционные: 208 PASS в двух строках · Покрытие: `coverage-r1.txt` (9 изменённых строк, все покрыты) · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Neon: `neon-review-1.json` (approve)

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestFreshSchemaHasNoLegacySettlementRegister` | да |
| 2 | `TestRunAllFreshCryptoLifecycleSchema`, `TestExpectedSchemaVersionMatchesPlatformMigrations`, `TestEmbeddedMigrationsAreConsistent` | да |
| 3 | `TestNewEngineHasNoBuiltInRegisters` | да |
| 4 | `TestDocumentRoutesBuildTheDefaultEngine` | да |
| 5 | интеграционные `trade`, `automotive` | да |
| 6 | `TestCompatible`, `TestAnAddOnRunsOnlyOnACompatibleBase` | да |
| 7 | `TestPlatformMigrationsHaveNoAccumulationRegisters` | да; после N2 проверено пробной миграцией: `SELECT 1; CREATE TABLE reg_c_movements` ловится, такие же строки в `--` и `/* */` — нет |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| 1 | neon | minor | spec_gap | `docs/automotive/README.md:19` | версия базы 1.0 там и в `docs/systems/configuration-layers.md:29` | принято, исправлено Lead |
| 2 | neon | minor | executor_error | `internal/architecture/configuration_storage_test.go:34` | якорь `^` и комментарии в шаблоне | принято, исправлено Lead (`sqlWithoutComments`) |
| 3 | neon | nit | tooling_gap | `.agents/consensus/bin/gates:50` | пустой каталог удалённого пакета в `coverpkg` | принято, исправлено Lead |

## Итог
На доработку: — · Исправлено Lead: #1–3 · Статус: approved
