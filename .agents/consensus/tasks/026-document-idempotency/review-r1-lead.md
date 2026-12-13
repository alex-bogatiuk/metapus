# Ревью Lead, цикл 1 (до чтения Astra)

Прочитано:
- `route_helpers.go` (дифф);
- `middleware/idempotency.go` (дифф целиком);
- `handlers/document_presenter.go` целиком, `handlers/document.go` (дифф);
- `crypto_invoice.go`, `sol-r1.md`, `coverage-r1.txt`.

Gates r1 зелёные. Тесты критериев запущены в прогоне gates. `TestRequiredDocumentIdempotencyIsNotWrappedTwice` и `TestDocumentHandlersDeclareTheirCommandBoundary` я перезапустил отдельно: оба PASS.

Проверено отдельно:
- **Порядок middleware.** `RequirePermission` стоит раньше границы: тело и ключ не читаются без права на действие.
- **Guarded-обработчики.** Оставлен прежний `group.Use(CommandIdempotency(true))`, новая граница на них не ставится (ветка `else if`). Ответы стандартных маршрутов treasury строит `respondMutation` под транзакцией executor, поэтому ошибка ссылок у них откатывает команду.
- **Ошибки.** Без `FailureMapper` (`Executor.Execute`) ошибка обработчика откатывает и `Acquire`. `default: c.Error(execErr)` добавляет в `c.Errors` ту же ошибку, а ErrorHandler выводит последнюю, так что ответ не дублируется.
- **`no_content` без презентера.** Значение `accepted` принимает таблица: ограничение на `outcome` в `00001_core.sql:217` — только `<> ''`. Читателей `outcome = 'success'` в коде нет.
- **`present`.** Маскирование до ссылок, как в `catalog_presenter.go`. `enrichReadResponse` теперь получает маскированную проекцию, раньше получал полный документ. Это строже и совпадает со справочниками.

| # | Важность | Файл | Замечание |
|---|---|---|---|
| L1 | nit | `handlers/document.go:223-226` | Ветка ошибки `present` в `Get` не покрыта. Тест ссылок — только на изменяющих маршрутах. |
| L2 | nit | `coverage-r1.txt` | `KeepsOwnCommandBoundary` и ветки отказа `ReplayPresenter` (нет читателя, неверный `ResourceID`) покрыты частично. Отказ доступа в `TestDocumentReplayReauthorizes` идёт через `Require`, ветки 61-62 и 68-69 — защитные. |

Блокеров и major у Lead нет.
