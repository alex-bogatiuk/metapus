Ты — архитектор ERP в регламенте «Консенсус двух архитекторов». Оцени черновик спецификации платформенного среза `.agents/consensus/tasks/029-typed-ref-queries/spec.md`: отборы списков и отчёты по составной ссылке (тип + ID).

Контекст: срез 028 (`.agents/consensus/tasks/028-composite-refs/spec.md`, закоммичен) ввёл `entity.TypedRef` в реквизитах, строках частей и измерениях регистров накопления, но явно отклонял отборы, сортировку и отчёты (его раздел 9). Пользователь решил доделать платформенные механизмы до бизнес-логики «Торговли»: 029 — отборы и отчёты, 030 — регистры сведений, надстройка и основание, 031 — функциональные опции реквизитов и измерений, 032 — суммы в валюте учёта. Первый потребитель — срез 027 «Открытые позиции» (`.agents/consensus/tasks/027-open-items/`, приостановлен).

Прочитай код:
- `internal/domain/filter/{resolved.go,types.go,builder.go}`, `internal/infrastructure/storage/postgres/filter/builder.go`, `internal/infrastructure/storage/postgres/filter_fields.go`;
- `internal/infrastructure/storage/postgres/{catalog_repo,document_repo}/base.go` (поля отбора, части), `internal/core/security/field_masker.go` (`ValidateListQueryReadPolicy`), `internal/domain/{service.go,document_service.go}`;
- `internal/metadata/{registry.go,typed_ref.go,inspector.go}`, `internal/configuration/configuration.go` (разрешение ключей `refs:`);
- `internal/domain/reports/schema/types.go`, `internal/infrastructure/reporting/compiler/*`, `internal/infrastructure/reporting/export/export.go`, пример набора `configurations/crypto/content/report_datasets.go`;
- `internal/infrastructure/storage/postgres/ref_resolver_repo.go`, `internal/domain/ref_resolver.go` (если есть), `internal/infrastructure/http/v1/auto_dto.go` (как 028 отдаёт `…Display`);
- `frontend/components/shared/{filter-sidebar.tsx,filter-config-dialog.tsx,report-page.tsx,compound-reference-field.tsx}`, `frontend/lib/{filter-utils.ts,report-filter-adapter.ts}`;
- `pkg/sdk/filter/filter.go`, `pkg/sdk/reports/schema/schema.go`.

Документы: `docs/systems/filtering.md`, `reporting-system.md`, `auth-security.md`, `docs/sdk/README.md`.

Оцени по схеме design-verdict:
- верна ли модель отбора (вид значения пары, отбор по виду через `<col>_type`, сравнение парами, `neq`/`nin` с пустыми) по сравнению с 1С (составной тип, `ТипЗначения`), ERPNext (Dynamic Link) и Odoo; хватит ли её 027;
- полнота поверхностей: списки, части, выгрузка и массовые действия по отбору, сохранённые представления, варианты отчётов, автоматизации и другие вызовы `filter.Resolve`/`BuildConditions`, метаданные, контракты, фронт. Что забыто;
- отчёты: представление после запроса через `RefResolver`, нейтральное представление недоступной цели, группировка, наборы с `Executor`, дерево полей, выгрузка; не раскрывает ли что-то лишнего;
- порядок сборки: строятся ли сейчас поля отбора репозиториев до разрешения ключей `refs:`, и что из этого следует;
- доказывают ли тесты критериев заявленное и реализуемы ли тестовые сущности и наборы в платформенных интеграционных тестах.

Каждое возражение — с файлом и строкой. Факты, которые ты не можешь проверить запуском, помечай как гипотезу. Lead проверит их опытом.
