# 026 — ревью, цикл 1

Gates: зелёные (`gates-r1.log`), но часть тестов критериев не запускалась (N3). Покрытие: `coverage-r1.txt` · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Astra: `astra-review-1.json`

## Матрица критериев
Критерии 1–9 и 11–13 доказаны тестами. Критерий 10 в gates не запускался: см. N3, Sol прогонял его отдельно. Критерий 3 проверяет первый эффект неполно: см. N4.

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | astra | major | executor_error | `middleware/idempotency.go:357` | `ResourceID` берётся из маскированного ответа. Если FLS скрывает `id`, сохраняется нулевой UUID, и повтор навсегда отвечает 403. | принято: `MaskForRead` обнуляет любое запрещённое поле, в том числе `id` (`field_masker.go:617-621`) |
| N2 | astra | major | spec_gap | `handlers/document_presenter.go:39` | Если у обработчика своя граница (`KeepsOwnCommandBoundary`) и `enrichReadResponse` падает после записи, клиент получает 500, а повтор создаёт второй документ. Раньше мутации обогащение не вызывали. | принято |
| N3 | astra | minor | tooling_gap | `integration:1` | Gates передают аргументы через `$args`, и кавычки становятся частью регулярного выражения. `TestRequiredDocumentIdempotencyIsNotWrappedTwice` и тесты Treasury в gates не запускались. | принято. Lead исправил `integration` сам (кавычки убраны, `InvoiceCheckout`). Lead пропустил: в своём ревью принял отсутствие теста в логе за особенность вывода |
| N4 | astra | minor | executor_error | `configurations/trade/content/document_idempotency_integration_test.go:159` | Первый эффект записи, перепроведения, проведения, отмены, пометки и удаления проверяется только ростом версии и числа событий. | принято |
| L1 | lead | nit | executor_error | `handlers/document.go:223-226` | Ветка ошибки `present` в `Get` не покрыта. | принято |
| L2 | lead | nit | executor_error | `document_presenter.go` | Защитные ветки `ReplayPresenter` покрыты частично. | записано без доработки |

## Итог
На доработку: N1, N2, N4, L1 · Lead сам: N3 · Без доработки: L2 · Статус: rework
