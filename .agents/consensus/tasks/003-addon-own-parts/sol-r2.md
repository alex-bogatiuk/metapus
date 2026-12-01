## Сделано

Исправил все принятые замечания цикла 1. Сохранённые строки отсутствующей части восстанавливаются в транзакции до первого хука базы или надстройки. Явно переданный срез остаётся заменой, включая очистку через `[]`.

## Замечания ревью

| Замечание | Изменение | Тест |
|---|---|---|
| N1 | Восстановление отсутствующего слота до хуков в `Update`, `PostAndSave` сохранённого черновика и `UpdateAndRepost`. | `TestAddOnPartExtension/update/{Update,PostAndSave,UpdateAndRepost}` — оба хука видят две строки, значения и `line_id` в БД сохранены, следующая запись с `[]` очищает часть. |
| N2 | Служебные колонки освобождены от FLS только для новых строк. У сохранённой строки `line_no` сверяется с БД. | `TestAddOnPartExtension/fieldPolicy` — один профиль отклоняет перестановку в каждой части, порядок в БД сохраняется. Новые строки под тем же профилем записываются. |
| N3 | Регистрация, SQL и FLS используют общие правила сопоставления JSON-имени и snake_case-префикса. | `TestRegisterTablePartRejectsConflictingPrefixes` — оба порядка регистрации дают панику с двумя именами, однословная часть проходит. |
| N5 | Проверка составных ссылок рекурсивно обходит типы полей с учётом циклов. | `TestAddPartRejects` — отказы для именованной обёртки, среза `TypedRef` и вложения через map, массив и указатель. |
| N6 | Повторная DB-колонка отклоняется при объявлении строки. | `TestAddPartRejects/duplicate_column` — ошибка называет `sku_code`. |
| N7 | FK-ошибка указывает JSON-поле только при подтверждённой колонке. | `TestStoredPartWriteErrorConfirmsForeignKeyColumn` — произвольное ограничение при пустом или неразбираемом `Detail` даёт ошибку без `field`. Совпадение с колонкой возвращает её JSON-имя. |
| L1 | Покрыл существующее поведение для читаемой, но закрытой на запись колонки. | `TestAddOnPartExtension/fieldPolicy` — прежнее значение проходит, изменение и очистка дают 403 с `details.field = "visitReasons.visit_note"`. |
| L2 | Покрыл существующий отказ для ссылки на явно зарегистрированный документ. | `TestAddPartRejects/custom_document_ref` — цель найдена по псевдониму в `customDocuments`, регистрация отклонена как ссылка на документ. |
| L3 | Добавил вводный комментарий к миграции `00004`. | `TestCustomerOrderRecommendationMigrationHeaderAutomotive` — описание назначения таблицы есть перед `goose Up`. |
| L4 | Переименовал оба индекса по соглашению `idx_<таблица>_<суффикс>`. | `TestCustomerOrderRecommendationsAutomotive` — новые имена сверяются с `pg_indexes` на свежей базе. |

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/infrastructure/http/v1` · `TestAddPartRejects` · `./internal/infrastructure/storage/postgres/document_repo` · `TestRegisterTablePartRejectsConflictingPrefixes` | Корректные объявления принимаются. Коллизии имён, таблиц, колонок и префиксов, неверные строки и ссылки отклоняются с указанием причины. Добавлены случаи N3, N5, N6 и L2. |
| 2 | `./cmd/scaffold` · `TestAddOnPartExtension/create` | Две строки, их ID, номера, ссылка, формула и результат хука совпадают в `POST`, `GET` и БД. При создании через Go хук получает выданные ID. |
| 3 | `./cmd/scaffold` · `TestAddOnPartExtension/update` | Пропуск и `null` сохраняют строки, `[]` очищает. Свой ID сохраняется, чужой и отсутствующий заменяются. Проверены удаление строки, read-only значения, формулы и `binding`. Во всех трёх путях Go-записи модель без слота сохраняет строки и ID, а хуки видят строки до записи. |
| 4 | `./cmd/scaffold` · `TestAddOnPartExtension/posting` | Проведение, отмена и пометка сохраняют строки и счётчик хука. `postImmediately`, `PostAndSave` сохранённого черновика и `repost` записывают часть. |
| 5 | `./cmd/scaffold` · `TestAddOnPartExtension/noBaseParts` | Создание, чтение, изменение и вкладка метаданных работают у документа без частей базы. |
| 6 | `./cmd/scaffold` · `TestAddOnPartExtension/fieldPolicy` | Проверены маскирование в ответе и на основании, восстановление скрытых значений, запрет записи и фильтрации. Перестановка под закрытым `line_no` даёт 403 для обеих частей. Читаемое защищённое значение можно вернуть неизменённым, изменение и очистка запрещены. |
| 7 | `./cmd/scaffold` · `TestAddOnPartExtension/rollback` · `./internal/infrastructure/storage/postgres/document_repo` · `TestStoredPartWriteErrorConfirmsForeignKeyColumn` | Ошибки хука, `Validate`, `CHECK` частей базы и надстройки дают 400. Именованный FK указывает подтверждённую колонку. При сбое перепроведения сохраняются версия, шапка, строки, реквизиты строк и движения. |
| 8 | `./cmd/scaffold` · `TestAddOnPartExtension/references` | Поиск и план удаления находят одного владельца для двух ссылок. Живой документ блокирует удаление элемента. После пометки удаляются оба объекта и строки части. |
| 9 | `./cmd/scaffold` · `TestAddOnPartExtension/filters` · `./internal/metadata` · `TestToFilterMetaIncludesAddedPartReference` · `frontend/tests/unit/exact-filters.spec.ts` | Метаданные и фронтенд формируют нужный путь. Оба префикса и многословная колонка проходят до SQL. Наборы для `eq`, `neq`, `null`, `not_null` совпадают с частью базы. |
| 10 | `./cmd/scaffold` · `TestAddOnPartExtension/legacy` | Старый документ читается с `[]`, вставка несколькими пачками сохраняет все строки в порядке `line_no`. |
| 11 | `./cmd/scaffold` · `TestAddOnPartExtension/metadata` | Штатная сборка отдаёт часть после базовой с подписью, колонками и типом ссылки. `SQLTable` проверен в реестре. Необъявленная коллекция базы вызывает панику. |
| 12 | `./internal/infrastructure/http/contracts` · `TestGeneratorAddedPart` · `frontend/tests/unit/route-extensions.spec.ts` · `frontend/tests/unit/table-part-rows.spec.ts` | Одна запись контракта на маршрут. Проверены проекция, копирование, допустимые ответы и отклонение лишних полей, неверных строк и необъявленных частей. |
| 12a | `./cmd/scaffold` · `TestAddOnPartExtension/copy` | Копия получает новые `line_id`, строки и идентификаторы источника сохранены. |
| 13 | `./configurations/automotive/content` · `TestCustomerOrderRecommendationsAutomotive` · `./configurations/automotive/domain/documents/customer_order_automotive` · `TestRecommendationValidate` | На свежей базе сохраняются VIN, реквизиты товарных строк и три варианта рекомендации. Проверены trim, ошибки валидации, совпадение движений, контракты и имена индексов. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/...` — прошла.
- `go test -short ./internal/infrastructure/... ./internal/metadata/... ./internal/core/... ./configurations/automotive/... ./pkg/sdk/...` — прошла.
- `golangci-lint run ./internal/... ./configurations/... ./pkg/... ./cmd/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — прошла для четырёх конфигураций.
- `cd frontend && npx tsc --noEmit && npm run lint && npm run test:unit` — прошла, 228 тестов. ESLint выдал существующее предупреждение о зависимости `basisSource`.
- `go test -tags integration -p=1 -count=1 -v -run 'Extension|Automotive' ./cmd/scaffold/... ./configurations/automotive/...` — прошла на PostgreSQL `localhost:55432`.
- `make check-configurations` и `git diff --check` — прошли.

## Отступления

- Нет.

## Вопросы к архитекторам

- Нет.