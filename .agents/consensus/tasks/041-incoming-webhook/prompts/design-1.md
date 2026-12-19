Оцени черновик спецификации `.agents/consensus/tasks/041-incoming-webhook/spec.md` (опыты Lead — `design-discussion.md`). Срез 040 (доставка в чаты) закоммичен: `8fe2f7f0`.

Прочитай код: `internal/domain/automations/rule.go`, `internal/application/automation/engine.go` и `payload.go`, `internal/infrastructure/storage/postgres/automation_rule_repo.go` и `outbox.go`, `internal/bootstrap/worker/worker.go` (ретрансляторы, `outboxHandler`), `internal/infrastructure/http/v1/router.go`, `routes_system.go`, `middleware/{tenant,idempotency,rate_limit,logger}.go`, `frontend/components/settings/automation-rule-form.tsx`, `frontend/lib/automation-rule-form.ts`, `docs/systems/automation-engine.md`.

Вопросы, по которым нужно твоё мнение:
1. Bearer-токен без HMAC и без токена в URL — достаточно ли для внедрений ERP (1С, SAP, Odoo, мониторинг)?
2. `generate_report` для входящего запроса: запретить при записи или выполнить `HandleScheduledReportRule`?
3. Отдельный ретранслятор на агрегат — оправдан ли лишний опрос на тенанта?
4. `CommandIdempotency` на публичном маршруте: запись и хранение отказов, рост `sys_idempotency`, порядок относительно проверки токена и предела тела.
5. Ограничение частоты только по IP: чего не хватает?

Ищи пропущенные состояния, обходы проверки токена, утечки токена, расхождения с кодом. Факты о библиотеках и PostgreSQL подтверждай местом в коде или опытом. Ответь по схеме design-verdict.
