# Задача 003, проектирование, раунд 1

Оцени черновик спецификации среза: `.agents/consensus/tasks/003-addon-own-parts/spec.md` — собственные табличные части надстройки у документов базы (этап B, срез 5).

Прочитай перед ответом:
- регламент и критерии: `.agents/consensus/protocol.md` (этап 1), шаблон `.agents/consensus/templates/spec.md`;
- план и контекст: `docs/automotive/architecture.md` (§4.2, §6, §7), `docs/systems/configuration-layers.md` («Этап B» — срезы 1–4, на которые опирается этот);
- спецификацию предыдущего среза как образец уровня детализации: `.agents/consensus/tasks/002-addon-line-fields/spec.md`;
- код, на который ссылается черновик: `internal/infrastructure/http/v1/auto_dto.go`, `auto_registration.go`, `auto_extension.go`, `auto_part_extension.go`, `extension_contracts.go`; `internal/infrastructure/storage/postgres/document_repo/parts.go`, `extended_parts.go`; `internal/core/entity/extension.go`; `internal/core/security/field_masker.go`, `field_policy.go`; `internal/metadata/registry.go`, `parts.go`; `internal/infrastructure/storage/postgres/ref_finder_repo.go`, `ref_deleter_repo.go`; `internal/domain/document_automation.go`; `frontend/lib/http-contracts.ts`; модель `configurations/trade/domain/documents/customer_order/model.go`; надстройка `configurations/automotive/`;
- документы механизмов из раздела «Сквозные механизмы платформы»: `docs/systems/filtering.md`, `marked-deletion.md`, `related-documents.md`, `auth-security.md`, `posting-engine.md`, `transactions.md`.

Что проверить в первую очередь:
1. Верны ли утверждения черновика о коде: что часть надстройки «автоматически» участвует в поиске ссылок, удалении помеченных и фильтрах через `TablePartDef.SQLTable`; что маскирование политик полей сейчас не видит части вне модели; что `Post`/`Unpost`/`SetDeletionMark` не пишут части. Если утверждение неверно — это `blocker` или `major` с `file:line`.
2. Раздел «Сквозные механизмы платформы»: нет ли механизма, который срез задевает, а черновик пропустил или описал неверно.
3. Решения о модели (часть как настоящая таблица, плоское имя, правила строки как у части базы, ссылки только на справочники) — как то же сделано в 1С (табличная часть расширения у заимствованного документа), SAP, ERPNext (child table через Customize Form / custom app), и что всплывает на внедрении.
4. Критерии приёмки: каждый ли проверяем и доказывает ли названный тест критерий целиком.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, … — номера сохраняются в следующих раундах.
