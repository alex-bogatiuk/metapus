# 008 — ревью, цикл 2

Gates: зелёные (`gates-r2.log`) · Интеграционные: 46 PASS, 0 FAIL/SKIP · Покрытие: `coverage-r2.txt` · Diff: `diff-r2.patch` (дельта: `diff-r2-delta.patch`) · Ревью Lead: `review-r2-lead.md` · Astra: `astra-review-2.json`

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 3 | `TestFilterBodiesRejectUnknownItemKeys` | да: оба маршрута, `scale` → 400 без вызова сервиса; после доработки Lead — ещё неизвестный оператор (400, `VALIDATION_ERROR`, `invalid filter`) |
| 9 | `TestInvoiceDecodesPaymentEventIdentityAndAmounts`, проверка типов TS SDK | да |
| 10 | `TestGenerationUsesHTTPFacadePresenceAndSpecialTypes` | да: `contract:"nullable"` даёт `| null` только необязательному срезу input |

Прежние N2–N4, L1 закрыты (подтвердила Astra); N1 цикла 1 — опыт `keepme`.

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | astra | major | tooling_gap | `.agents/consensus/bin/gates:76` | имена баз для удаления берутся из всего вывода, тест может добавить строку | принято, исправил Lead: берётся только первая строка каждой метки (раннер печатает их до `go test`). Опыт: заглушка раннера печатает после своих строк `Integration database: metapus_integration_victim` → удалены только `metapus_migrations_aaa` и `metapus_integration_bbb` |
| N2 | astra | minor | tooling_gap | `.agents/consensus/bin/gates:75` | очистка до проверки PASS; ошибка `DROP` не в статусе | принято, исправил Lead: проверка PASS до очистки, `ON_ERROR_STOP` и отказ `DROP` → строка красная. Опыт: пустая выборка — базы не удаляются, code=1; отказ `DROP` — code=1 и сообщение |
| N3 | astra | minor | spec_gap | `docs/reference/json-contracts.md:94` | тег `contract:"nullable"` не описан | принято, описал Lead: область (срезы input), приоритет `required`, пример `filter?: FilterItemInput[] \| null` |
| N4 | astra | minor | spec_gap | `handlers/filter_bodies_test.go:59` | нет случая отказа `ValidateItems` после декодирования | принято, добавил Lead: неизвестный оператор на обоих маршрутах, точные `code`/`message`, ноль вызовов сервиса |

Замечание Astra из сводки: при неверном формате фильтра и отсутствии права на действие ответ теперь 400 раньше 403 — порядок проверок «разбор тела → права» общий для обработчиков; записано без доработки.

## Итог
На доработку: — (все четыре исправил Lead, проверено опытом и `go test`/`http-contracts -check`/lint) · Статус: approved после согласия владельца; повторный цикл Astra не запускался.
