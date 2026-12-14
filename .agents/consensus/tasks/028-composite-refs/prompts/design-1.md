Ты — архитектор ERP в регламенте «Консенсус двух архитекторов». Оцени черновик спецификации платформенного среза `.agents/consensus/tasks/028-composite-refs/spec.md`: составная ссылка (тип + ID) для реквизитов шапки, полей табличных частей и измерений регистров накопления.

Контекст: срез 027 (`.agents/consensus/tasks/027-open-items/spec.md`, `design-discussion.md`) упёрся в то, что измерение регистра указывает на один тип. Пользователь решил сначала сделать механизм в платформе, а 027 перепроектировать на него.

Прочитай код:
- `internal/core/entity/typed_ref.go`, `internal/metadata/{inspector.go,registry.go}`;
- `internal/domain/registers/accumulation/{schema.go,register.go,control.go,movements.go}`, `internal/infrastructure/storage/postgres/register_repo/accumulation.go`, `db/migrations/00005_accumulation_registers.sql`, пример DDL регистра `db/configuration/trade/00006_trade_money.sql`;
- `internal/infrastructure/storage/postgres/{struct_utils.go,authorized_read.go,keyset_scan.go,ref_finder_repo.go,ref_deleter_repo.go,related_doc_repo.go}`, `document_repo/parts.go`;
- `internal/infrastructure/http/v1/{auto_dto.go,auto_registration.go,auto_added_part.go,basis.go}`;
- `internal/domain/{document_service.go,header_document_service.go}`, `internal/domain/ref_resolver.go`;
- `internal/infrastructure/reporting/compiler/resolver.go`;
- `frontend/components/shared/{compound-reference-field.tsx,table-part-editor.tsx,filter-config-dialog.tsx}`, `frontend/lib/{metadata-columns.ts,form-layout.ts,schemas/entity-values.ts}`.

Документы: `docs/systems/posting-engine.md`, `filtering.md`, `marked-deletion.md`, `related-documents.md`, `data-import.md`, `auth-security.md`, `db/migrations/README.md`, `docs/sdk/README.md`.

Оцени по схеме design-verdict:
- верна ли модель (две колонки, имя сущности в типе, список типов в теге, без «произвольного» типа) по сравнению с 1С, ERPNext, Odoo, и хватит ли её потребителям 027: документ расчётов в регистрах долгов и авансов, строка расшифровки платежа;
- что заменяет внешний ключ, и нет ли пути к висячей ссылке: запись против удаления, движения регистров, табличные части, перепроведение;
- полнота поверхностей: слой хранения и scany, DTO, `refs`, FLS, фильтры, поиск ссылок, движения документа, сообщения контроля, фронт. Что забыто;
- не меняет ли срез поведение существующих полей и что ломает удаление встраиваемого `TypedRef`;
- доказывают ли тесты критериев то, что заявлено, и реализуемы ли тестовые сущности в платформенных интеграционных тестах.

Каждое возражение — с файлом и строкой. Факты, которые ты не можешь проверить запуском, помечай как гипотезу. Lead проверит их опытом.
