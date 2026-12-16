Ты — архитектор ERP в регламенте «Консенсус двух архитекторов». Оцени черновик спецификации среза `.agents/consensus/tasks/031-register-field-names/spec.md` по схеме ответа.

Контекст: коммит `8a74a474` (последний в `main`) ввёл правило — поле в CEL-выражении `doc.<поле>` называется одним именем, тем, что даёт `/meta`. У регистров накопления срез 030 назвал поля в `/meta` колонками, поэтому в CEL появился особый режим `security.ByColumn`. Пользователь требует единый подход во всех сущностях: JSON-имена в `/meta` и CEL у регистров, как у справочников и документов.

Прочитай:
- `docs/systems/auth-security.md` (разделы «FLS», «Регистры накопления», «4. CEL Policy Engine»), `docs/systems/posting-engine.md` (декларативные регистры), `docs/systems/reporting-system.md` (регистры как источники);
- `internal/domain/registers/accumulation/schema.go`, `internal/core/entity/register.go` (`MovementBase`);
- `internal/infrastructure/reporting/registermeta/registermeta.go`, `internal/infrastructure/http/v1/register_metadata.go`;
- `internal/core/security/cel_engine.go` (`ByColumn`, `DocFields`), `internal/core/security/cel_projection.go`;
- `internal/infrastructure/storage/postgres/policy_projection.go`, `internal/infrastructure/storage/postgres/authorized_read.go`;
- `internal/application/readaccess/movements.go`, `internal/infrastructure/readpolicy/register.go`;
- `internal/infrastructure/http/v1/handlers/policy_rule.go`, `internal/metadata/registry.go` (`PolicyKey`, `FieldPolicyVocabulary`);
- `internal/infrastructure/reporting/compiler/register_bind.go`, `meta_builder.go`;
- фронтенд: `frontend/components/settings/security-profile/*`, `frontend/hooks/useSecurityPolicyRules.ts`, и всё, что читает `/meta` регистров.

Особо проверь:
1. Найдены ли все потребители `FieldDef.Name` полей регистра, которые полагаются на равенство имени и колонки (сервер и фронтенд).
2. Верно ли решение по `recorder` и заголовочным полям (`period`, `recordType`), не ломает ли смена имени отчёты, фильтры, моки, выгрузку.
3. Достаточно ли критериев приёмки и тестов; всё ли честно в разделе сквозных механизмов (в т.ч. `pkg/sdk`).
4. Нет ли более простого или более правильного способа добиться одного правила имён.

Каждое возражение — с файлом и строкой. Факты, которые ты не можешь проверить запуском, помечай как гипотезу: Lead проверит их опытом.
