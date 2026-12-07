# Задача 017, ревью, цикл 1

Проверь реализацию среза 017 «Блокировка справочника: загрузка из файла без взаимоблокировок» по согласованной спецификации.

Материалы:
- спецификация: `.agents/consensus/tasks/017-catalog-lock/spec.md`; решения раунда 1 и опыт Lead — `design-discussion.md`; твои замечания проектирования — `neon-design-1.json`;
- полный diff от HEAD, включая новые файлы: `.agents/consensus/tasks/017-catalog-lock/diff-r1.patch`;
- отчёт исполнителя с матрицей и опытами без механизма (overlay): `.agents/consensus/tasks/017-catalog-lock/sol-r1.md`;
- строки без покрытия: `.agents/consensus/tasks/017-catalog-lock/coverage-r1.txt`;
- gates зелёные: `gates-r1.log`, `integration-r1.log`.

Читай изменённые функции целиком в рабочем дереве. Проверь:
1. Каждый критерий приёмки: тест доказывает утверждение во всех названных состояниях, детерминированно и без зависаний. Открой каждый тест, особенно `cmd/scaffold/import_lock_integration_test.go`, `configurations/trade/content/price_type_import_queue_integration_test.go`, `internal/infrastructure/storage/postgres/catalog_repo/lock_integration_test.go`, изменения `contract_price_type_integration_test.go` и `price_type_integration_test.go`.
2. Платформа: `catalog_repo/lock.go` (ключ, проверки, `LockCatalogWithTimeout`: меньший `lock_timeout`, возврат только при успехе, `55P03` → `ErrCatalogBusy`), `hierarchy.go` на общем ключе, `auto_import.go` (блокировка вне точек сохранения, `dryRun`, 409, прерывание цикла, разбор ошибок строк после смены сигнатуры `importRow`), `command_repository.go`, `apperror`.
3. Валюта платформы: блокировка в `prepareForCreate`/`prepareForUpdate` и изменённая проверка ISO-кода (ошибки БД больше не глотаются). Нет ли регресса.
4. `trade`: `Reader`/`Writer`, `BeforeSave`, `LockReads` в `contract_trade.BeforeWrite`, `FOR SHARE` в `Main`. Нет ли новой взаимоблокировки или повышения «разделяемая → исключительная».
5. Документация (`transactions.md`, `data-import.md`, README `trade` и `automotive`, SDK) и версии (SDK 5.3.0, `trade` 4.0.0 / 5.3.0, `automotive.BaseVersion` 4.0.0).

Замечания Lead (без тебя) — `review-r1-lead.md`; не читай его до своего вывода.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, …; у каждого — файл, строка, тяжесть и причина (`spec_gap`, `executor_error`, `design_change`, `pre_existing`, `tooling_gap`).
