# 022 — раунд реализации 3 (Lead вместо Sol)

Sol начал доработку по `prompts/rework-2.md`, но остановился на лимите Codex (код 75, сброс в 09:06). Ожидание продолжения пользователь остановил и поручил Lead закончить раунд: «Закончи вместо Sol». Независимость ревью цикла 3 поэтому держится на Astra: код этого раунда писал Lead.

От Sol остались:
- последовательность `sys_register_import_queue_position_seq`, колонка `queue_position` и `CHECK` в `00011`;
- порядок захвата по `queue_position`;
- заготовка `lease.go` (`attemptLease`, `AttemptClock`);
- перевод `execute`/`renew` на неё.

Lead проверил заготовки, оставил их без изменений и дописал остальное.

## По замечаниям

| # | Исправление | Тест, который падает без исправления |
|---|---|---|
| A29 | `Start` под блокировкой регистра берёт `queue_position=nextval(...)`. `claimNext` сравнивает и сортирует по `queue_position`. Индекс очереди — (`register_key`, `queue_position`). `live_lease_guard` моделирует более раннюю позицию, а не метку. | `TestRegisterImportConcurrency/claim_before_commit`. Триггер задерживает UPDATE захвата A до COMMIT, у B метка `queued_at` на час раньше. Второй `Claim` не захватывает B. После A выполняется B, `A.finished_at ≤ B.started_at`, итоговая цена из B. С прежним `(queued_at,id)` тест падает (проверено). |
| A30 | `checkWorksheet` возвращает наибольший индекс `t="s"`. Значение берётся из последнего `<v>` и последнего атрибута `t`, как в Unmarshal. Пустое значение пропускается, пробелы, нецелое и отрицательное отклоняются, вложенная ячейка отклоняется. Если индекс есть, `checkSharedStrings` строго читает `xl/sharedStrings.xml` до конца: имя без учёта регистра, как в Excelize, неоднозначное имя отклоняется. Элементы `si` считаются только прямыми потомками корня `sst`. `si` в другом месте отклоняется, потому что потоковый и обычный пути Excelize считают их по-разному. Индекс должен быть меньше числа `si`. | `TestRegisterImportRun/xlsx_shared_strings`: ячейка артикула — последняя общая строка, таблица строк больше 32 МиБ, перед последним `si` синтаксическая ошибка. С отключённой проверкой загрузка `replace` завершается `completed` с цифрами вместо артикула (проверено). С проверкой — `failed`, «Файл не читается как XLSX», область регистра равна исходной. Юнит-тесты: `shared_string_*`, `shared_strings_*`, `nested_cell`. |
| A31 | `attemptLease.confirm(requestStarted)`: срок равен началу запроса плюс `LeaseDuration`. Ответ после срока или после истечения прежнего локального срока сразу отменяет контекст с причиной `leaseUnconfirmed`. Таймер `AttemptClock.AfterFunc` отменяет контекст по сроку, а устаревший таймер после продления ничего не делает. `observationError` больше не решает о сроке. | Юнит: `TestAttemptLease*` (отсчёт от запроса, поздний ответ, продление после локального истечения, `close`). Интеграционный `TestRegisterImportLeaseOutage`: A на `BeforeFinish` под блокировкой регистра, `Publish` и `Renew` всё время с ошибкой, такт управляемых часов. A не вызвала `Finish`, данные откатились, advisory-блокировок нет, `Set` проходит. Задание осталось `running` с токеном A. После истечения аренды в БД B завершает его: `run` 2, `failures` 1. |
| A32 | `workbookXML` один раз снимает BOM UTF-8 в начале части, это общий путь для `decodePart` и строгих частей. `strictPart` проверяет корень по полному имени: локальное имя и пространство SpreadsheetML, обычное или строгое. Второй корень и текст вне корня отклоняются. | `TestCheckWorkbook`: `byte_order_mark` (до исправления отклонялся), `second_byte_order_mark`, `strict_namespace`, `prefixed_root`, `foreign_namespace`, `no_namespace`, `foreign_root`, `second_root`, `text_after_root`, `truncated`. |
| A33 | Общая `checkUnzipLimit(*zip.Reader)` для воркера и предпросмотра. Предпросмотр XLSX читает буфер и проверяет каталог ZIP до Excelize. Кроме того, `openWorkbook` даёт Excelize свой `TmpDir` и удаляет его при ошибке открытия и при `Close`. Так же закрыты и другие ошибки `ReadZipReader` после выгрузки частей. | `TestRegisterImportRun/xlsx_unzip_limit`: в книге часть `sheet9.xml` больше 32 МиБ перед заполнителем, `TMPDIR` изолирован. После 400 предпросмотра и после `failed` воркера каталог пуст. Без исправления в каталоге остаются `excelize-*` (проверено). Юнит `TestWorkbookUnzipLimit`: размер объявлен в каталоге ZIP, ответ — ошибка валидации, каталог пуст. |
| A34 | — | `TestRegisterImportRun/upsert`: проба `Chunk` останавливает первый проход на части 1, подаётся такт `Publish`. Через API: `bytesRead` = 4 МиБ (< размера файла), фаза `reading`, строк 0. В конце — точный итог, как раньше. |
| L7 | вместе с A32 | `TestCheckWorkbook`: `strict_relationships`, `strict_relationship_attribute`, `ambiguous_relationship`, `missing_relationship_attribute`, `first_sheet_elsewhere` (первый лист — `data.xml`, а `sheet1.xml` битый), `missing_first_sheet`. |

## Документация
- `data-import.md`: предел распаковки до Excelize в предпросмотре и воркере, временный каталог открытия, строгая проверка корня и BOM, таблица общих строк и индексы.
- `transactions.md`: `queue_position` вместо порядка по часам, локальный срок аренды от начала запроса, отмена попытки по сроку.
- `spec.md`: порядок очереди и индекс приведены к `queue_position`, это решение Lead по A29.

## Проверки Lead
- `go build ./...`, `go vet ./...`, `go vet -tags integration ./...`, `golangci-lint run` по затронутым пакетам — без замечаний.
- `go test ./internal/application/registerimport/ ./internal/infrastructure/importing/` — зелёные.
- `go run ./cmd/integration-test -run '^(TestRegisterImport.*)$' ./cmd/scaffold/ ./internal/bootstrap/worker/` — зелёные (56 с).
- Без исправления A29, A30 и A33 их тесты падают; вывод — в разделах выше. Регрессия A31 проверена юнит-тестами `lease_test.go`: прежний путь не отменял попытку по сроку.

Полный прогон — `gates-r3.log`.
