Ревью цикла 1 задачи `.agents/consensus/tasks/028-composite-refs/spec.md` (редакция 3, agreed; обсуждение — `design-discussion.md`).

Материалы в папке задачи:
- полный diff от HEAD — `diff-r1.patch`;
- отчёт исполнителя — `sol-r1.md` и `sol-r1-full.md`. Это материал для проверки, а не истина. Sol не смог запустить интеграционные тесты и Playwright в своей песочнице; gates их запустили;
- изменённые строки без покрытия — `coverage-r1.txt`;
- логи gates — `gates-r1.log`, `integration-r1.log` (все зелёные, 1705 PASS). Playwright-тест `frontend/tests/typed-ref-field.spec.ts` gates не запускают.

Проверь:
1. Выполнен ли каждый пункт «Что входит» и каждый из 15 критериев. Открой каждый тест матрицы и убедись, что он утверждает заявленное и не прошёл бы при неверной логике. Особенно критерии 4 (гонки), 5, 6 (правило регистратора и сторно по сохранённому состоянию), 10, 12.
2. Изменённые функции целиком:
   - `internal/domain/posting/engine.go` (`PostStored`);
   - `internal/domain/registers/accumulation/{register.go,schema.go,control.go}`;
   - `internal/infrastructure/storage/postgres/{typed_guard.go,typed_rows.go,struct_utils.go,ref_finder_repo.go,ref_deleter_repo.go}`;
   - `internal/domain/{document_service.go,header_document_service.go,service.go}`;
   - `internal/infrastructure/http/v1/{auto_registration.go,auto_dto.go,read_metadata.go}`;
   - `db/migrations/00005_accumulation_registers.sql`;
   - `frontend/components/shared/compound-reference-field.tsx`.
3. Регрессии существующих полей, регистров, удаления помеченных, связанных документов и оплат `trade`.
4. Все ли пути построения сервисов получают проверку составных ссылок — не только автоматическая регистрация.

Ответ — по схеме review-verdict. Для каждого замечания укажи файл и строку и опиши сценарий воспроизведения.
