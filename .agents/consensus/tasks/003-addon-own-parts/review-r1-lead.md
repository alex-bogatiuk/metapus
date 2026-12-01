# 003 — ревью Lead, цикл 1 (независимо, до ответа Astra)

Gates r1: зелёные, 11 шагов. Покрытие: без покрытия 54 из 524 изменённых строк (`coverage-r1.txt`).

## Матрица критериев
Я открыл каждый тест из отчёта Sol: `cmd/scaffold/added_part_integration_test.go` целиком, а также `TestAddPartRejects`, контракты и фронтенд выборочно. Каждый подтест проверяет состояние в БД, а не только ответ:
- **create:** формула и хук, `line_id` при создании через Go;
- **update:** пропуск и `null`, чужой `lineId`; документ, собранный заново без слота, — строки сохранены; явный пустой срез — часть очищена;
- **posting:** счётчик хука, `PostAndSave` с `version > 1`;
- **fieldPolicy:** `List` и `ListIDs` с обоими префиксами, ввод на основании;
- **rollback:** именованный FK, откат `repost` со сверкой движений;
- **references:** `PlanDeletion` и `DeleteMarked`;
- **filters:** точные наборы, равенство с `goods.item_id`, `suggested_item_id`;
- **legacy:** больше одной пачки;
- **metadata:** `SQLTable` в реестре, паника необъявленной коллекции;
- **copy.**

Все критерии 1–13 и 12a доказаны.

## Код
Изменённые функции я прочитал целиком: `auto_added_part.go`, `parts.go` (общий `storedPart`, `AddedPartStore`, `writeError`), `auto_dto.go`, `auto_extension.go`, `auto_registration.go`, `routes_documents.go`, `field_masker.go`, `document_repo/base.go`, `basis.go`, `extension_contracts.go`, `inspector.go`, `frontend/lib/http-contracts.ts`, миграцию и потребителя.
- Отсутствующий слот при записи сохранённого документа обработан в `writePart`: строки перечитываются и кладутся на документ. Сохранность чужой записи (N13) соблюдена.
- Хранилище частей общее для базы и надстройки (`storedPart.load/save`), код не скопирован.
- Порядок хуков совпадает со спецификацией: `installAddedParts` после `installPartExtensions`.
- `ExtractForeignKeyField` и раньше возвращал camelCase, поэтому смены формата `details.field` у частей базы нет.

## Замечания

| # | Важность | Причина | Файл | Замечание |
|---|---|---|---|---|
| L1 | minor | executor_error | `internal/infrastructure/http/v1/auto_added_part.go:307,310` | FLS-ветка «колонку можно читать, но нельзя писать» не покрыта. Неизменённое значение проходит, а изменение или очистка такой колонки должны дать 403. Тест `fieldPolicy` проверяет только колонку, скрытую и для чтения, и для записи |
| L2 | minor | executor_error | `auto_added_part.go:193-197` | Критерий 1 требует отказа для ссылки на документ по псевдониму `ReferenceTypes()`. Ветка для явно зарегистрированных документов (`customDocuments`) не покрыта: проверен только путь через `knownReferences` |
| L3 | nit | executor_error | `db/configuration/automotive/00004_automotive_customer_order_recommendations.sql` | Нет вводного комментария о назначении таблицы, как у `00001`–`00003` |
| L4 | nit | executor_error | там же | Имена индексов не по соглашению `idx_<таблица>_<суффикс>` (`idx_doc_customer_orders__goods_document`) |
