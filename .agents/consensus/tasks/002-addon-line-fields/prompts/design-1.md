# Проектирование задачи 002, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/002-addon-line-fields/spec.md` — реквизиты надстройки к строкам табличных частей документов базы (этап B, срез 4).

С чего начать (не ограничение — смотри шире, если нужно):
- как устроены уже сделанные срезы: `docs/systems/configuration-layers.md` (раздел «Этап B»), `internal/infrastructure/http/v1/auto_extension.go`, `internal/infrastructure/storage/postgres/extension_repo/`, `document_repo/extension.go`;
- механика табличных частей: `internal/infrastructure/storage/postgres/document_repo/parts.go` (`SaveParts` удаляет и вставляет строки заново с теми же `line_id`), `internal/infrastructure/http/v1/auto_dto.go` (`autoPart.apply` — сохранение строк по `lineId`), `internal/domain/header_document_service.go` (`loadParts`/`saveParts` во всех путях записи);
- политики полей частей: `internal/core/security/field_policy.go`, `field_masker.go`;
- значения расширений на объекте: `internal/core/entity/extension.go`;
- потребитель: `configurations/trade/domain/documents/customer_order/model.go` (`GoodsLine`), `configurations/automotive/`, `db/configuration/automotive/`;
- что ждёт план: `docs/automotive/architecture.md` §4.2, §6, §7.

Оцени по существу:
1. Ключевое решение — значения строк на документе, а не в модели строки, и запись строк надстройки сразу после `SaveParts` (каскад от удаления строк части). Верно ли это на всех путях записи и чтения? Что сломается при операциях, которые пересоздают строки (заполнение на основании, закрытие заказа, копирование документа, будущие табличные части надстройки)?
2. Семантика «пропуск реквизита в строке с `lineId` сохраняет значение» и «нулевое значение строки не хранится» — нет ли противоречия, например при очистке значения до нулевого?
3. Полнота раздела «Сквозные механизмы платформы» и решения «не входит» (ссылки, фильтры, формулы в строках): что из отложенного на самом деле нужно в этом срезе, чтобы он был корректен?
4. Как это решено в 1С (реквизиты расширения у табличных частей типовых объектов), SAP (append-структуры позиций, `CI_`-include), ERPNext (Custom Field у child table) — и что из их опыта внедрения стоит учесть.
5. Проверяют ли критерии приёмки и их тесты то, что заявлено.

Ответь строго по схеме.
