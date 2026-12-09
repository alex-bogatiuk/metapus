Ты — архитектор ERP-систем в регламенте консенсуса Metapus. Роль: `.agents/consensus/roles/architect.md`.

Оцени черновик спецификации `.agents/consensus/tasks/022-register-import/spec.md` (фоновая загрузка регистров сведений: части файла через JSON, задание воркера, COPY, прогресс, журнал).

Прочитай:
- план: `docs/automotive/architecture.md` (разделы 6 и 7);
- `docs/systems/data-import.md`, `posting-engine.md` (регистры сведений), `transactions.md`, `marked-deletion.md`, `auth-security.md`, `multi-tenancy.md`;
- код: `internal/domain/registers/information/`, `internal/infrastructure/storage/postgres/register_repo/information.go`, `internal/infrastructure/importing/table.go`, `internal/infrastructure/http/v1/auto_import.go`, `internal/infrastructure/http/v1/permissions.go`, `internal/bootstrap/worker/worker.go`, `internal/configuration/runtime.go`, `internal/application/readaccess/principal.go`, `internal/infrastructure/storage/postgres/catalog_repo/lock.go`, `internal/bootstrap/server/server.go` (предел тела), `db/migrations/`;
- архитектурные правила: `.agents/rules/GLOBAL.md` и тесты `internal/architecture/`.

Проверь особенно:
- раздел «Сквозные механизмы платформы» — нет ли пропусков;
- корректность конкурентности: аренда и повтор, блокировка регистра, длинная транзакция, `FOR SHARE` ссылок против удаления помеченных, отмена;
- права: исполнение в воркере от имени автора, RLS/CEL/FLS ссылок, кто видит журнал;
- нарезку среза (что отложено в 023/024) и семантику `replace`/`scope`, периода — как это решено в 1С (загрузка в регистр сведений, «Загрузка данных из файла» БСП) и в других ERP;
- достаточность и проверяемость критериев приёмки.

Ответ — строго по схеме.
