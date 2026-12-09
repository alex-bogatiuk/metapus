## Сделано

| Замечание | Исправление | Проверка |
|---|---|---|
| A16 | `Start` держит транзакционную блокировку очереди регистра до COMMIT и получает её до присвоения `queued_at`. `Claim` отдельно исключает любую другую действующую аренду этого регистра. | `TestRegisterImportConcurrency/concurrent_starts`, `live_lease_guard` |
| A17 | Воркер находит XML первого листа через связи книги и читает его строгим XML-декодером до EOF до применения файла. | `TestRegisterImportRun/xlsx_truncated` обрывает XML первого листа с именем второй ZIP-части. ZIP проходит CRC, SHA-256 правильный, подготовленный `replace` оставляет всю область прежней. |
| A18 | `fields` и `plan` учитывают признак справочника из `CatalogLookup`. | `TestRegisterImportUpload/document_reference` регистрирует реальный документ с таблицей, получает 422 на `start` и сверяет статус `uploading`. |
| A19 | `data-import.md` описывает выбор кодировки предпросмотра по первым 64 КиБ. | `TestRegisterImportUpload/fields_preview` сверяет в исходном порядке ровно первые 10 из 11 разных строк. `TestRegisterImportCSVTwoPasses` использует предложенное сопоставление для CSV с поздним байтом Windows-1251. |
| A20, L5 | Порог выгрузки XML Excelize на диск — 32 МиБ, суммарный предел распаковки XLSX — 640 МиБ. | `TestRegisterImportRun/xlsx_unzip_limit` проверяет отказ предпросмотра и воркера. `TestMeasureRegisterImportWorkbookRSS` измеряет обе операции на книге с листом и таблицей общих строк больше порога. |
| A21 | Первые 1000 ошибок отбираются по номеру строки и позиции заголовка файла. Поля без заголовка идут после сопоставленных по порядку схемы. Ошибка константы области имеет номер строки 0. | `TestRegisterImportErrors/sequence_cursor` использует переставленные колонки и проходит границу 1000 внутри строки. `TestRegisterImportRun/replace/scope` сверяет позиции ошибки области и ошибки строки. |
| A22 | Общее правило `apperror.PublicRowError` ограничивает диагностику публичными 4xx. Загрузка справочников сохраняет сообщения, сформированные при разборе значений, и применяет то же правило к ошибкам адаптеров. | `TestRegisterImportErrorPrivacy/*` сверяет статус и журнал автора для публичной ошибки, обёрнутой ошибки БД, внутреннего 4xx и ошибки без статуса. `TestImportRowFailureShowsOnlyClientErrors` проверяет тот же фильтр у справочников. |
| A23 | Гонки PUT используют настоящий `Service.Put` и барьер в порте перед записью. | `TestRegisterImportUpload/serialization/*` показывает, что `start` ждёт блокировку, а очистка видит обновлённую активность. |
| A24 | Такты `Publish` и `Renew` управляются тестом. Проверки наблюдают результат настоящего условного `Finish`. | `TestRegisterImportCancel/before_final_update`, `TestRegisterImportLease/*`. Проверены текущий токен после истечения аренды, старый токен при живой аренде B, позднее продление через монитор и `Finish=false` под блокировкой. |
| A25 | Тест положительно проверяет промежуточный прогресс каждой фазы и сверяет итоговые байты и применённые строки. | `TestRegisterImportRun/upsert` |
| A26 | Для `replace` регистра без измерений возвращается отдельная причина отказа. | `TestRegisterImportRun/replace/periods` передаёт правильный период `Day` и сверяет 422, код и сообщение. |
| A28 | Повторён изолированный замер, в отчёт включены фактические планы PostgreSQL с буферами и границы измерения. | `TestMeasureRegisterImportReplaceMillion` |
| L1 | Временные ошибки публикации и продления журналируются и повторяются в пределах подтверждённой аренды. При истечении без подтверждения исполнитель откатывает работу и оставляет повтор условному захвату по часам БД. | `TestRegisterImportMonitor/transient_publish_and_renew`, `cancellation_during_publish_outage` |
| L2 | CSV читается из БД двумя проходами. Первый сверяет SHA-256 и определяет кодировку, второй разбирает файл без промежуточного CSV на диске. | `TestRegisterImportCSVTwoPasses` сверяет обращения к обеим частям в обоих проходах, байты и результат разбора. |
| L3, A27 | Проверена боевая сборка компонента из списка компонентов воркера и выполнение его цикла `Run`. | `./internal/bootstrap/worker` · `TestRegisterImportComponent` проверяет готовность на схемах 10 и 11 и выполнение API-задания с реальной ссылкой на валюту. Отмена при сбое публикации проверена в `TestRegisterImportMonitor`. |
| L4 | После терминального восстановления `Claim` сразу ищет следующее задание. | `TestRegisterImportClaimContinuesAfterRecovery` завершает просроченную отмену, удаляет её части и выполняет следующий прайс одним вызовом `RunOne`. |

## Критерии приёмки

Интеграционные тесты в таблице относятся к `./cmd/scaffold`, кроме явно указанных пакетов.

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/domain/registers/information` · `TestImportRequiresIndependent`, `./internal/infrastructure/http/v1` · `TestRegisterImportPermissions` | `Recorder` с `Import` отклоняется. Право «загрузка» появляется только у регистра с `Import`. |
| 2 | `TestRegisterImportUpload/chunks`, `fields_preview`, `serialization`, `document_reference`, `TestRegisterImportCSVTwoPasses` | Части приняты вне порядка и повторно. Неверные номер, размер, хеш, неполный файл и превышение обоих пределов дают 422. Проверены старт без предпросмотра, замена части после него, отказ на неверном SHA-256 файла, права, сериализация настоящего PUT со стартом и очисткой, отказ для ссылки на документ и два прохода по частям. |
| 3 | `TestRegisterImportUpload/fields_preview`, `document_reference` | Сверены колонки, подписи, обязательность, ссылки, колонка валюты, периодичность, сопоставление и все 10 из 11 различных строк. Поля требуют права регистра, предпросмотр — ещё и авторства. Для документа таблица справочника отсутствует. |
| 4 | `TestRegisterImportRun/upsert` | Сверены все 200 000 строк CSV и существующая запись вне файла. На барьерах зафиксированы четыре фазы, положительные промежуточные байты, строки и применение, монотонность, точные итоговые байты и строки. Итог `completed`, событие одно. |
| 5 | `TestRegisterImportRun/xlsx`, `xlsx_truncated`, `xlsx_unzip_limit`, `TestMeasureRegisterImportWorkbookRSS` | Сверены ключи и значения всех 20 000 строк XLSX. Оборванный лист отклонён, превышение лимита распаковки отклонено обоими путями, выполнены замеры памяти на крупном листе с shared strings. |
| 6 | `TestRegisterImportErrors/row_errors`, `authorized_references`, `sequence_cursor` | Сверены ошибки чисел, обязательных полей, валюты, отсутствующих, неоднозначных, помеченных и групповых ссылок и обеих строк дубликата. Проверены FLS, RLS, CEL и UUID без права чтения. Из 1500 ошибок на переставленных колонках сохранены и прочитаны по одной первые 1000 в порядке файла. |
| 7 | `TestRegisterImportRun/dry_run` | Прогноз `replace` равен двум записям и одному удалению. Параллельный `Set` проходит при открытой транзакции проверки. После отката сохраняется только его изменение. |
| 8 | `TestRegisterImportRun/replace/scope`, `replace/periods`, `xlsx_truncated` | Замещение ограничено поставщиком и периодом, константа области заполняет измерение. Проверены отсутствующая и пустая области, чужая строка, неизвестная ссылка области, обязательный период, приведение `Second` и отказ `sub_index` с корректным периодом. Оборванный XLSX сохраняет всю область. |
| 9 | `TestRegisterImportRun/period` | Период берётся из файла и из запроса, день хранится с началом суток UTC. Пропущенный период отклоняется. Файл с одним заголовком и файл с пустым хвостом дают `EMPTY_FILE` без изменения регистра. |
| 10 | `TestRegisterImportCancel/*`, `TestRegisterImportMonitor/cancellation_during_publish_outage` | Проверены отмена передачи и очереди, откат подготовки и `dryRun`, обе очередности отмены с финальным UPDATE, удаление частей до конца аренды, восстановление отмены остановленного исполнителя и отмена через продление при сбое публикации. |
| 11 | `TestRegisterImportLease/*` | Просроченный текущий и устаревший токены не продлевают аренду, не меняют прогресс и не фиксируют результат. После перехвата до блокировки сохраняется промежуточный `Set` и остаётся одно событие. Позднее продление проведено через монитор. При перехвате под блокировкой наблюдается `Finish=false` A, затем B применяет файл. Три истечения аренды дают `failed`. |
| 12 | `TestRegisterImportConcurrency/ordinary_writes`, `queue_order`, `concurrent_starts`, `live_lease_guard` | Во время подготовки `Set` проходит, во время применения `Set` и `Delete` ждут либо получают 409. Новый ключ области сохраняется после замещения. Два старта с барьерами COMMIT и два исполнителя показывают одну активную попытку, конечная цена из второго файла. Живые `running` и `cancel_requested` блокируют захват даже при более ранней метке другого задания. Другой регистр работает параллельно, `dryRun` соблюдает очередь. |
| 13 | `TestRegisterImportPermissionRevoked/*` | Отзыв права после запуска даёт `FORBIDDEN`. Смена организации после разрешения ссылки даёт ошибку строки под `FOR SHARE`. Записи регистра сохраняются в исходном состоянии. |
| 14 | `TestRegisterImportConcurrency/delete_referenced/*` | Выявляется пометка после подготовки. Импорт ждёт завершения конкурентного удаления и получает ошибку строки. После COMMIT ссылка регистра без FK видна в плане и блокирует удаление через `liveReference`. |
| 15 | `TestRegisterImportReferences` | HTTP-план показывает ссылки `Recorder`, независимого регистра без импорта и ссылочного ресурса. FK-источник представлен один раз. Сверены ключи, подписи, поля, счётчики и отсутствие `sourceId`. |
| 16 | `TestRegisterImportConcurrency/interrupted/*`, `TestRegisterImportMonitor/transient_publish_and_renew` | `55P03` после пакета откатывает данные и увеличивает `failures`. Новый `run` показывает нулевой прогресс и завершается успешно. Три занятости и штатная остановка лимит не расходуют. `57014` завершает задание без повтора. Временные ошибки монитора оставляют одну успешную попытку. |
| 17 | `TestRegisterImportVisibility`, `TestRegisterImportErrorPrivacy/*` | Точные наборы ключей чужого статуса и журнала, 403 для чужих ошибок, подробности у автора и администратора. Событие содержит только регистр и статус. Технические сообщения скрыты и в собственном статусе и журнале. |
| 18 | `TestRegisterImportCleanup`, `TestRegisterImportClaimContinuesAfterRecovery` | Неактивная передача истекает с удалением частей, свежая активность сохраняет старое задание, завершённое 91 день назад удаляется. Части просроченной отмены удаляются перед обработкой следующего файла. |
| 19 | `TestRegisterImportTenants`, `./internal/bootstrap/worker` · `TestRegisterImportComponent` | Изоляция исполнения, статуса и журнала по тенанту. Боевой компонент объявляет готовность на схеме 11 после отказа на 10 и проводит файл от API до `completed` и записи регистра. |
| 20 | `./internal/core/version` · `TestExpectedSchemaVersionMatchesPlatformMigrations`, `go run ./cmd/http-contracts -check` | Версия схемы совпадает с миграциями. Маршруты и DTO проверены во всех четырёх конфигурациях. |

## Проверки

- `go build ./...`, `go vet ./...`, `go vet -tags integration ./...` — прошли.
- `go test -short ./...` — прошёл. Включает пакеты архитектуры, версии, SDK и обеих загрузок.
- `golangci-lint run ./...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — прошёл для `none`, `crypto`, `trade` и `automotive`.
- `go test -tags integration -p=1 -count=1 -v -run '^TestRegisterImport' ./cmd/scaffold/ ./internal/bootstrap/worker/` — прошёл на PostgreSQL по `METAPUS_TEST_ADMIN_DSN`, 66 тестов и подтестов.
- `go test -tags integration -p=1 -count=1 -run '^(TestDeclaredCatalogLoadsItemsFromAFile|TestSubordinateCatalogImport)$' ./cmd/scaffold/` — прошёл.
- Go overlay, контроль чувствительности — удаление блокировки PUT, проверки XML, условия живой аренды другого задания и проверки срока продления вызвало ожидаемые падения соответствующих тестов.

## Замер

PostgreSQL 17.11, хост arm64, `work_mem=4MB`, `shared_buffers=128MB`. Каждый замер запускался отдельным процессом тестов с `-tags integration -p=1 -count=1`. RSS — максимум процесса Go по `getrusage(RUSAGE_SELF)`. В него входят подготовка базы, построение книги или CSV и передача через HTTP. Колонки «до» и «после» показывают две точки одного накопительного максимума. Память PostgreSQL в замер RSS не входит.

### XLSX (A20)

`TestMeasureRegisterImportWorkbookRSS/preview` и `TestMeasureRegisterImportWorkbookRSS/worker`. Книга содержит 200 000 строк и 5 649 455 байт в ZIP, 42 600 465 байт XML листа и 44 600 391 байт XML shared strings. Замер времени предпросмотра начинается перед HTTP-вызовом после передачи частей и заканчивается после получения и проверки десяти строк. Замер времени воркера начинается после передачи частей и `start`, включает захват, проверку XML, обработку и COMMIT, заканчивается после проверки итога задания.

| Операция | Время | RSS до | RSS после |
|---|---:|---:|---:|
| Предпросмотр | 0,847 с | 94,9 МиБ | 95,9 МиБ |
| Воркер | 7,390 с | 101,8 МиБ | 105,2 МиБ |

Отдельный тест `xlsx_unzip_limit` подтвердил отказ на корректном ZIP с суммарной распаковкой больше 640 МиБ.

### Миллион строк (A28)

`TestMeasureRegisterImportReplaceMillion`. CSV 32 277 882 байта, записан 1 000 000 строк, удалено 500 000 прежних записей области, подтверждено 10 000 разных ссылок.

| Фаза | Время |
|---|---:|
| Захват, права, чтение дважды, SHA-256 и `COPY` до начала разрешения | 1,431 с |
| Разрешение ссылок до начала проверки ключей | 3,850 с |
| Проверка ключей и области до попытки захвата блокировки | 3,449 с |
| Взятие блокировки, барьер писателя, повторная проверка, применение и COMMIT | 10,843 с |

Максимальный RSS до старта воркера — 223,3 МиБ, после — 236,3 МиБ. В фазу применения входит ожидание тестового барьера до появления параллельного писателя и работа `auto_explain`. Создание файла и HTTP-передача предшествуют отсчёту времени фаз. Ожидание `Set` измерено от входа в вызов до возврата — 10,010 с, итог 409 `IMPORT_IN_PROGRESS`.

Фактические планы из `auto_explain` сохранены ниже. Для `delete` и `upsert` показан первый пакет.

#### `victims`

```text
duration: 468.777 ms  plan:
Query Text: CREATE TEMP TABLE pg_temp.mp_import_deletes ON COMMIT DROP AS SELECT row_number() OVER () AS _n, target."supplier_id", target."article" FROM "reg_sub_offer" target WHERE target."supplier_id" = (SELECT "supplier_id" FROM pg_temp.mp_import_rows WHERE _line=0) AND NOT EXISTS (SELECT 1 FROM pg_temp.mp_import_rows row WHERE row._line>0 AND target."supplier_id" = row."supplier_id" AND target."article" = row."article")
WindowAgg  (cost=80342.71..129441.73 rows=1 width=33) (actual rows=500000 loops=1)
  Buffers: shared hit=5687 read=6649, local hit=5 read=45974 written=104, temp read=10574 written=10574
  InitPlan 1
    ->  Index Scan using mp_import_rows_pkey on mp_import_rows  (cost=0.42..8.44 rows=1 width=16) (actual rows=1 loops=1)
          Index Cond: (_line = 0)
          Buffers: local hit=4 read=1
  ->  Hash Anti Join  (cost=80334.26..129433.27 rows=1 width=25) (actual rows=500000 loops=1)
        Hash Cond: (target.article = "row".article)
        Buffers: shared hit=5687 read=6649, local hit=5 read=45974 written=104, temp read=10574 written=10574
        ->  Seq Scan on reg_sub_offer target  (cost=0.00..24836.00 rows=1000000 width=25) (actual rows=1000000 loops=1)
              Filter: (supplier_id = (InitPlan 1).col1)
              Buffers: shared hit=5687 read=6649, local hit=4 read=1
        ->  Hash  (cost=60984.51..60984.51 rows=1000700 width=26) (actual rows=1000000 loops=1)
              Buckets: 131072  Batches: 16  Memory Usage: 4582kB
              Buffers: local hit=1 read=45973 written=104, temp written=5300
              ->  Seq Scan on mp_import_rows "row"  (cost=0.00..60984.51 rows=1000700 width=26) (actual rows=1000000 loops=1)
                    Filter: ((_line > 0) AND (supplier_id = (InitPlan 1).col1))
                    Rows Removed by Filter: 1
                    Buffers: local hit=1 read=45973 written=104
JIT:
  Functions: 19
  Options: Inlining false, Optimization false, Expressions true, Deforming true
```

#### `delete`

```text
duration: 3.498 ms  plan:
Query Text: DELETE FROM "reg_sub_offer" target USING pg_temp.mp_import_deletes victim WHERE victim._n > $1 AND victim._n <= $2 AND target."supplier_id" = victim."supplier_id" AND target."article" = victim."article"
Delete on reg_sub_offer target  (cost=0.85..7783.10 rows=0 width=0) (actual rows=0 loops=1)
  Buffers: shared hit=4617 read=383 dirtied=195 written=221, local hit=4 read=10
  ->  Nested Loop  (cost=0.85..7783.10 rows=952 width=12) (actual rows=1000 loops=1)
        Buffers: shared hit=3617 read=383 written=221, local hit=4 read=10
        ->  Index Scan using mp_import_deletes__n_idx on mp_import_deletes victim  (cost=0.42..43.46 rows=952 width=32) (actual rows=1000 loops=1)
              Index Cond: ((_n > '0'::bigint) AND (_n <= '1000'::bigint))
              Buffers: local hit=4 read=10
        ->  Index Scan using reg_sub_offer_pkey on reg_sub_offer target  (cost=0.42..8.13 rows=1 width=31) (actual rows=1 loops=1000)
              Index Cond: ((supplier_id = victim.supplier_id) AND (article = victim.article))
              Buffers: shared hit=3617 read=383 written=221
```

#### `upsert`

```text
duration: 165.167 ms  plan:
Query Text: WITH picked AS MATERIALIZED (SELECT _line, "supplier_id", "article", "price", "currency_id", "quantity", "flag" FROM pg_temp.mp_import_rows
		WHERE _line > $1 ORDER BY _line LIMIT $2), applied AS (
			INSERT INTO "reg_sub_offer" ("supplier_id", "article", "price", "currency_id", "quantity", "flag") SELECT "supplier_id", "article", "price", "currency_id", "quantity", "flag" FROM picked
			ON CONFLICT ("supplier_id", "article") DO UPDATE SET "price"=EXCLUDED."price", "currency_id"=EXCLUDED."currency_id", "quantity"=EXCLUDED."quantity", "flag"=EXCLUDED."flag"
			RETURNING 1)
		SELECT coalesce((SELECT max(_line) FROM picked),0),count(*) FROM applied
Aggregate  (cost=1613.77..1613.78 rows=1 width=12) (actual rows=1 loops=1)
  Buffers: shared hit=106080 read=4182 dirtied=5650 written=597, local hit=29583 read=501
  CTE picked
    ->  Limit  (cost=0.42..963.76 rows=10000 width=63) (actual rows=10000 loops=1)
          Buffers: local hit=29583 read=501
          ->  Index Scan using mp_import_rows_pkey on mp_import_rows  (cost=0.42..96401.68 rows=1000700 width=63) (actual rows=10000 loops=1)
                Index Cond: (_line > 0)
                Buffers: local hit=29583 read=501
  CTE applied
    ->  Insert on reg_sub_offer  (cost=0.00..200.00 rows=10000 width=81) (actual rows=10000 loops=1)
          Conflict Resolution: UPDATE
          Conflict Arbiter Indexes: reg_sub_offer_pkey
          Tuples Inserted: 0
          Conflicting Tuples: 10000
          Buffers: shared hit=106080 read=4182 dirtied=5650 written=597, local hit=29583 read=501
          ->  CTE Scan on picked  (cost=0.00..200.00 rows=10000 width=81) (actual rows=10000 loops=1)
                Buffers: local hit=29583 read=501
  InitPlan 3
    ->  Aggregate  (cost=225.00..225.01 rows=1 width=4) (actual rows=1 loops=1)
          ->  CTE Scan on picked picked_1  (cost=0.00..200.00 rows=10000 width=4) (actual rows=10000 loops=1)
  ->  CTE Scan on applied  (cost=0.00..200.00 rows=10000 width=0) (actual rows=10000 loops=1)
        Buffers: shared hit=106080 read=4182 dirtied=5650 written=597, local hit=29583 read=501
```

## Отступления

- На воркере после проверки ZIP и XML исходные части XLSX читаются повторно для Excelize. Первый сжатый буфер становится недоступен перед открытием второго. Excelize буферизует сжатый архив целиком в пределах 100 МиБ.
- Предпросмотр CSV использует согласованную выборку в 64 КиБ. Для неоднозначного префикса распознанные заголовки могут отличаться от результата полного прохода. Воркер сверяет сопоставление с фактическими заголовками до применения.
- Запись в `.agents/consensus/tasks/022-register-import/sol-r2.md` отклонена политикой файловой системы. Отчёт сохранён в `sol-r2.md` в корне рабочего каталога.

## Вопросы к архитекторам

Нет.
