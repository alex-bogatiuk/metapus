Ты — архитектор ERP в регламенте «Консенсус двух архитекторов». Оцени черновик спецификации `.agents/consensus/tasks/039-dead-api-leftovers/spec.md`: судьба четырёх мест публичного API платформы без рабочих потребителей. Пользователь просил принять решение по ним вместе с тобой, поэтому главное — твоё мнение по существу каждого из A–D, а не только по оформлению среза.

Прочитай код:
- A: `internal/metadata/registry.go` (строки 75–130, `EntityActionUI`, `EntityActionDef`), `frontend/components/shared/auto-form.tsx` (строки 160–180, 1130–1150), `configurations/crypto/content/document_registrations.go` (строки 170–180, 590–600);
- B: `internal/domain/posting/engine.go` (строки 110–240, 255–300, 315–345, 400–425), `internal/core/tx/` (`OnCommit`), `internal/domain/document_automation.go`, `internal/infrastructure/http/v1/auto_registration.go` (вызов `WithOutboxEvents` в `AutoDocument.Build`), `internal/infrastructure/http/v1/typed_ref_integration_test.go` (тесты `TestTypedRefRecorderRuleStored` и `TestTypedRefInvalidMovementHTTP`), `configurations/trade/content/settlement_parties.go:40–70`;
- C: `internal/core/entity/attributes.go`, `internal/core/entity/base.go` (строки 25–110);
- D: `internal/core/json/json.go` (строки 1–60), `internal/core/json/json_test.go:60–75`, `configurations/crypto/domain/crypto/network_policy.go` (строки 40–80), `configurations/crypto/domain/crypto/resource_provider.go:60–75`, `configurations/crypto/infrastructure/storage/postgres/crypto_repo/network_policy.go` (строки 110–150, 210–250).

Документы: `docs/systems/posting-engine.md`, `docs/systems/automation-engine.md` (раздел 2), `docs/systems/extension-api.md`, `docs/sdk/CHANGELOG.md` (раздел 10.0.0), `.claude/skills/metapus-architecture/SKILL.md`.

Оцени по схеме design-verdict:
- **A.** Нужны ли в ERP-платформе действия в строке списка как объявленная возможность метаданных (1С: команды формы списка и контекстное меню; ERPNext: list view actions, `listview_settings`; SAP Fiori: row actions в List Report)? Верно ли удалить флаг без рендерера, или он должен остаться как часть контракта?
- **B.** Нужны ли отдельные фазы «до транзакции проведения» и «после commit» рядом с `ValidateInTransaction`, outbox-событием `posted` и `tx.OnCommit` (1С: `ПередЗаписью`/`ОбработкаПроведения`/`ПриЗаписи`, подписки на события; ERPNext: `before_submit`/`on_submit`, `doc_events` в hooks.py)? Что потеряет расширение, если их не будет? Как переписать два теста, сохранив то, что они доказывают?
- **C.** Нужны ли типизированные геттеры JSONB-реквизитов в публичном API расширений (1С: дополнительные реквизиты и сведения БСП; ERPNext: Custom Fields, `doc.get`)? Или прикладной код должен работать с типизированными полями моделей?
- **D.** Глобальный числовой формат `time.Duration` (наносекунды) против явного формата у каждого поля. Что лучше для внешнего API и интеграций, для отказоустойчивости при добавлении новых полей, для единообразия с тем, как ERP-системы передают интервалы (ISO 8601 duration, секунды)?
- **Тесты и сквозные механизмы:** доказывают ли критерии заявленное, что пропущено.

Каждое возражение — с файлом и строкой. Факты, которые ты не можешь проверить запуском, помечай как гипотезу: Lead проверит их опытом.
