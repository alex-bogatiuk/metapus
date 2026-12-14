Раунд 2. Ты принял участие в раунде 1 (твой ответ — `.agents/consensus/tasks/027-open-items/astra-design-1.json`).

Lead принял все 14 возражений и переписал спецификацию: `.agents/consensus/tasks/027-open-items/spec.md` (редакция 2). Ответы Lead по каждому — в `.agents/consensus/tasks/027-open-items/design-discussion.md`.

Главные изменения:
- охрана заказа с авансом (п. 7 «Что входит», критерий 11);
- правило порядка блокировок: зависимость от накладной держит контроль регистра, зависимость от заказа — `FOR SHARE` в `LockPostingResources` у оплаты и `FOR UPDATE` строки заказа до чтения аванса;
- контракт пропуска, `null` и `[]` при создании и изменении (п. 6);
- сумма основания по заказу;
- права на основание;
- календарный день срока;
- переписанные критерии.

В поле `responses_to_lead` ответь по каждому N1–N14: закрыто ли возражение новой редакцией. Затем оцени редакцию 2 как целое по схеме design-verdict. Особенно проверь:
- верен ли анализ взаимоблокировок по коду `internal/domain/posting/engine.go`, `internal/domain/document_service.go`, `internal/domain/header_document_service.go` и `UpdateAndRepost` (`Repo.Update` до `Post`);
- реализуема ли охрана заказа через `pkg/sdk` (`posting.Module`, `PostingResourceLocker`, хуки сервиса) без изменения платформы;
- нет ли противоречий между пунктами.

Новые возражения — с файлом и строкой. Непроверенные факты помечай как гипотезу.
