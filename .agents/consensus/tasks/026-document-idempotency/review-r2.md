# 026 — ревью, цикл 2

Ревью провёл только Lead: пользователь велел не запускать Astra после второго цикла и доделывать найденное самому. Gates r2 зелёные. В `integration-r2.log` есть все тесты критериев, включая `TestRequiredDocumentIdempotencyIsNotWrappedTwice` и тесты Treasury.

| # | Замечание цикла 1 | Итог |
|---|---|---|
| N1 | `ResourceID` из маскированного ответа | закрыто: `SetCommandResource` передаёт ID и версию в буфер; тесты `hidden_id`, `hidden_id_and_version` |
| N2 | Обогащение после собственного коммита | закрыто: без транзакции ответ не дополняется; тесты `enrichment_after_commit`, `enrichment_in_transaction` |
| N3 | Кавычки в `integration` | закрыто Lead в цикле 1, тесты есть в логе r2 |
| N4 | Первый эффект команд | закрыто: проверяются сумма, проведение, движения, остатки, пометка |
| L1 | Ветка ошибки `Get` | закрыто: `TestDocumentResponseFailureOnGet` |

Новые замечания Lead:
- L3 (nit, docs): в `04-request-lifecycle.md` не было сказано, что после собственного коммита ответ не дополняется. Lead дописал сам.

Статус: approved после согласия пользователя.
