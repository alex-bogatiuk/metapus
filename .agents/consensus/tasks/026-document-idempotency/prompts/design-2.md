Раунд 2. Ответы Lead на твои возражения раунда 1 — `.agents/consensus/tasks/026-document-idempotency/design-discussion.md`. Обновлённая спецификация — `spec.md` того же каталога.

Главные изменения дизайна:
1. Документ не хранит ошибок вообще (п. 2): executor без `FailureMapper`, ошибка откатывает строку ключа.
2. Guarded-обработчики (treasury) не меняются (п. 8).
3. `KeepsOwnCommandBoundary` для CryptoInvoice и архитектурный тест (п. 7, 9, критерий 13).
4. `DELETE` в охвате, предел 8 МиБ, тело читается до транзакции.

Ответь в поле `responses_to_lead` по каждому своему возражению: accept или отстаивай с аргументом. Новые возражения дай в `objections`: только к изменённым местам и только blocker/major. Схема — design-verdict.
