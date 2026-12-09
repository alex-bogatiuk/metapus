# 022 — ревью, цикл 1

Gates: зелёные после `fix-gates-1` · Интеграционные: `TestRegisterImport.*` зелёные · Покрытие: `coverage-r1.txt` (1723 изменённые строки, 373 без покрытия) · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Astra: `astra-review-1.json`

Первый вызов Astra упал на лимите Codex (код 75), повтор прошёл в 04:04. К повтору `review-r1-lead.md` уже лежал в рабочем дереве, и Astra его прочла: в ответе есть `responses_to_lead` по L5. Её замечания A16–A28 с замечаниями Lead почти не пересекаются, совпадает только A27/L3. Поэтому независимость ревью считаю сохранённой. Урок на будущее: до повтора вызова архитектора держать черновик Lead вне `$T`.

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestImportRequiresIndependent`, `TestRegisterImportPermissions` | да |
| 2 | `TestRegisterImportUpload/*` | частично: гонки `PUT` держат блокировку из теста, а не из `Service.Put` (A23); ссылка на документ проходит `start` (A18) |
| 3 | `TestRegisterImportUpload/fields_preview` | частично: 11 одинаковых строк, проверяется только первая; кодировка предпросмотра и воркера может различаться (A19) |
| 4 | `TestRegisterImportRun/upsert` | частично: монотонность допускает нулевой прогресс (A25) |
| 5 | `TestRegisterImportRun/xlsx` | частично: оборванный XML листа не проверен (A17), память XLSX не измерена (A20) |
| 6 | `TestRegisterImportErrors/*` | частично: порядок ошибок по схеме, а не по файлу (A21) |
| 7 | `TestRegisterImportRun/dry_run` | да |
| 8 | `TestRegisterImportRun/replace/*` | частично: отказ `sub_index` может случиться из-за периода (A26); оборванный XLSX при `replace` (A17) |
| 9 | `TestRegisterImportRun/period` | да |
| 10 | `TestRegisterImportCancel/*` | частично: монитор может прервать A раньше `Finish` (A24) |
| 11 | `TestRegisterImportLease/*` | частично: старый токен проверяется только после `completed`, позднее продление — в обход монитора (A24) |
| 12 | `TestRegisterImportConcurrency/ordinary_writes`, `queue_order` | частично: постановка в очередь с задержкой до COMMIT не проверена, и это реальный дефект (A16) |
| 13 | `TestRegisterImportPermissionRevoked/*` | да |
| 14 | `TestRegisterImportConcurrency/delete_referenced/*` | да |
| 15 | `TestRegisterImportReferences` | да |
| 16 | `TestRegisterImportConcurrency/interrupted/*` | да |
| 17 | `TestRegisterImportVisibility` | да для полей; содержимое внутренней ошибки не проверено (A22) |
| 18 | `TestRegisterImportCleanup` | да |
| 19 | `TestRegisterImportTenants` | частично: боевая сборка компонента не запускается (L3/A27) |
| 20 | `TestExpectedSchemaVersionMatchesPlatformMigrations`, `http-contracts -check` | да; в отчёте замера нет фактических планов (A28) |

## Проверка фактов Lead

- **A16.** Спецификация, §6.1: захватить можно, «только если у регистра нет задания `running`/`cancel_requested` с действующей арендой». В `Claim` (`import_attempts.go:18-26`) этой проверки нет, есть только `NOT EXISTS` по более раннему `(queued_at, id)`. `Start` (`import_jobs.go:130-136`) присваивает `queued_at=clock_timestamp()` до COMMIT. Сценарий Astra воспроизводится по коду:
  1. Задание A получает время t1 и задерживается до COMMIT.
  2. Задание B получает время t2 > t1, фиксируется и захватывается.
  3. После COMMIT A становится головой очереди и захватывается при `running` B.
- **A17.** `excelize@v2.10.1/rows.go:106` — `token, _ := rows.decoder.Token()`, `:166` — то же в `Columns`. Ошибку декодирования XML Excelize отбрасывает, конец листа неотличим от обрыва. Контрольная сумма ZIP проходит, если книга собрана корректно, а оборван сам XML листа.
- **A18.** `ImportCatalogLookup` возвращает `def.TableName` и `ok=false` для документа (`import_catalog.go:9-10`). `fields` (`plan.go:22`) теряет `ok`, поэтому проверка `RefTable == ""` в `plan` документ пропускает.
- **A22.** Образец `publicRowError` (`auto_import.go:702-705`) требует 4xx и исключает `CodeInternal`/`CodeDatabase`. `failed` (`worker.go:153-158`) пропускает любой `AppError` с `HTTPStatus < 500`, в том числе с нулевым статусом.
- **A23.** Тест (`register_import_races_integration_test.go:341-348`) берёт `f.jobs.Get(ctx, id, true)` сам, до `Service.Put`.

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| A16 | astra | blocker | executor_error | `import_attempts.go:18`, `import_jobs.go:130` | Постановка с задержкой до COMMIT даёт две попытки регистра в `running`, старый прайс применяется последним | принято |
| A17 | astra | blocker | executor_error | `stream.go:170` | Оборванный XML листа XLSX принимается за конец листа; при `replace` недостающие ключи удаляются | принято |
| A18 | astra | major | executor_error | `plan.go:22` | Ссылка регистра на документ проходит `start` | принято |
| A20 | astra, lead (L5) | major | executor_error | `stream.go:148` | XLSX держит в памяти архив и распакованные части до 320 МиБ на часть, в том числе в HTTP-предпросмотре | принято: `UnzipXMLSizeLimit` оставить прежним (выгрузка XML на диск раньше), `UnzipSizeLimit` поднять пропорционально; замер RSS XLSX в предпросмотре и воркере. L5 закрывается этим замечанием |
| A22 | astra | major | executor_error | `worker.go:153` | Внутренний `AppError` с 4xx или без статуса попадает в журнал задания (CWE-209) | принято: общее правило публичности для обеих загрузок |
| A23 | astra | major | executor_error | `register_import_races_integration_test.go:343` | Гонки `PUT` не доказывают блокировку в `Service.Put` | принято |
| A24 | astra | major | executor_error | `register_import_races_integration_test.go:256` | Монитор во время барьера может прервать A; старый токен не проверен при живой аренде B | принято: такты `Publish`/`Renew` управляются тестом |
| A19 | astra | minor (у Astra major) | executor_error | `stream.go:73` | Кодировка предпросмотра по 64 КиБ, воркера — по всему файлу; тест предпросмотра на одинаковых строках | принято с понижением: расхождение возможно только у файла со смешанной кодировкой, и тогда воркер отказывает в `positions`, а не пишет неверные данные. Нужно: тест на 11 различных строк со сверкой всех 10 и запись в `data-import.md`, что предпросмотр определяет кодировку по первым 64 КиБ |
| A21 | astra | minor (у Astra major) | executor_error | `import_stage.go:157` | Ошибки одной строки упорядочены по схеме регистра, а не по колонкам файла | принято с понижением: меняется только порядок и состав на границе 1000. Спецификация («в порядке файла») это требует, исправить |
| L1 | lead | minor | executor_error | `worker.go:203-225`, `execute.go:166` | Разовая ошибка `Publish`/`Renew` даёт `failed` `INTERNAL` без повтора | принято |
| L2 | lead | minor | executor_error | `stream.go:35-64` | CSV до 1 ГиБ копируется во временный файл на воркере, после падения файл остаётся | принято: два прохода по частям из БД, без диска |
| L3/A27 | lead, astra | minor | executor_error | `bootstrap/worker/register_import.go:19-34` | Боевая сборка компонента и цикл `Run` не проверены | принято |
| A25 | astra | minor | executor_error | `register_import_integration_test.go:415` | Монотонность прогресса допускает нули | принято |
| A26 | astra | minor | executor_error | `register_import_values_integration_test.go:193` | Отказ `sub_index` наследует период `Second` | принято |
| A28 | astra | minor | executor_error | `sol-r1-full.md:56` | Фактических планов с буферами в отчёте нет, границы замера RSS не указаны | принято |
| L4 | lead | nit | executor_error | `import_attempts.go:31-33` | После отмены просроченного задания цикл спит секунду | принято, по желанию Sol |

## Ответ Astra на отклонённые
Отклонённых нет. Два major понижены до minor с принятием (A19, A21). Это не спор о факте, поэтому раунд ответа не нужен.

## Итог
На доработку: A16, A17, A18, A20, A22, A23, A24, A19, A21, L1, L2, L3/A27, A25, A26, A28 (L4 — по желанию) · Записано без доработки: — · Статус: rework
