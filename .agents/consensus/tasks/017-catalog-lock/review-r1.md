# 017 — ревью, цикл 1

Gates: зелёные (`gates-r1.log`, шаг `configurations` прошёл) · Интеграционные: зелёные, 65 подтестов (`integration-r1.log`) · Покрытие: `coverage-r1.txt` · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Neon: `neon-review-1.json` (approve)

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1–2 | `TestLockCatalog`, `TestLockCatalogWithTimeout` | да |
| 3 | `TestImportsOfOneCatalogQueue/opposite_row_order` | да; без блокировки — `40P01` (опыт Sol) |
| 4 | `TestImportsOfOneCatalogQueue/*` | да; 10 с самой загрузки не проверены связкой (N2): таймаут проверен в `TestLockCatalogWithTimeout` |
| 5 | `TestBeforeSave`, `TestBeforeWrite` | да |
| 6–8 | `TestPriceTypeMainsSwapCurrencies`, `TestPriceTypeImportsQueue/*`, `TestContractPriceTypeLocksCurrency/*` | да; опыт без `LockReads` отличает ожидание справочника от строки |
| 9 | `TestCurrencyWritesLockTheCatalog` + новый `TestCurrencyWriteHooksLockTheCatalogFirst` (Lead) | да; режим `ExclusiveLock` теперь проверяется (N3) |
| 10–11 | версии, прежние тесты | да; дополнительно прогнаны `TestConcurrentCommandExecutor…` и тест иерархии через `cmd/integration-test` |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | neon | minor | spec_gap | `currency/service.go` | нет unit-теста изменённых хуков валюты | исправил Lead: `TestCurrencyWriteHooksLockTheCatalogFirst` (порядок вызовов, ошибки блокировки и проверки ISO, 409) |
| N2 | neon | minor | spec_gap | `auto_import.go:188` | мутабельная `importLockTimeout` без писателей; WARN пишет не фактическое ожидание | исправил Lead: константа `_importLockTimeout`, в WARN `waited` и `max_wait`. Связка 10 с не тестируется (держать 10 с в тесте — дорого) |
| N3 | neon | minor | executor_error | `cmd/scaffold/import_lock_integration_test.go:89` | ожидание не проверяет режим `ExclusiveLock` | исправил Lead |
| N4 | neon | minor | executor_error | `auto_import.go:231-237` и др. | непокрытые ветки: отмена контекста, ошибка `LockReads`, не-`55P03` ошибка | в журнал: ветки ошибок; поведение тривиально |
| N5 | neon, lead (L1) | minor | pre_existing | `auto_import.go:385` | дубликат проверки таймаута; `40P01` в строке не прерывает загрузку; таймаут посреди файла — 500 | дубликат убран Lead (`postgres.IsLockOrStatementTimeout`, общий с `command_repository.go`). Поведение `40P01` и ответ 500 на таймаут — в журнал отдельной темой |
| N6 | neon | minor | spec_gap | `catalog_repo/lock.go:97` | два round-trip на блокировку (проверка изоляции) | в журнал: оптимизация для больших загрузок договоров |
| N7 | neon | minor | spec_gap | `contract_trade/model.go:49` | мягкое ребро трёх транзакций при ленивом `LockReads` | ограничение записано Lead в `transactions.md` |
| N8 | neon | nit | executor_error | `cmd/scaffold/import_lock_integration_test.go:41` | горутины запросов без `WaitGroup` в `t.Cleanup` | в журнал: порядок cleanup с затвором требует перестройки теста |
| L2 | lead | nit | executor_error | `price_type_repo/repo.go` | нет doc-комментариев | исправил Lead |
| L3 | lead | nit | executor_error | `catalog_repo/hierarchy.go` | общий текст ошибки изоляции | без изменений |

## Итог
На доработку: — · Исправлено Lead: N1, N2, N3, N5 (дубликат), N7, L2 · Записано без доработки: N4, N5 (поведение), N6, N8, L3 · Статус: approved (ожидает коммита)
