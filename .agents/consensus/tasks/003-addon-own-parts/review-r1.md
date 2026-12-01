# 003 — ревью, цикл 1

Gates: зелёные, 11 шагов (`gates-r1.log`) · Интеграционные: зелёные (`integration-r1.log`) · Покрытие: 54 из 524 изменённых строк без покрытия (`coverage-r1.txt`) · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Astra: `astra-review-1.json`, вердикт `rework`

Ревью Astra прервал лимит подписки Codex в 20:10. Та же сессия продолжила его после сброса, в 02:26. Время ответа — 342 с, 3,45 млн токенов на входе (3,25 млн из кэша).

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestAddPartRejects` | частично: нет отказов для составной ссылки внутри структуры или среза (N5), для повторной физической колонки (N6), для двух частей базы с совпадающими префиксами (N3), для ссылки на явно зарегистрированный документ (L2) |
| 2 | `TestAddOnPartExtension/create` | да |
| 3 | `TestAddOnPartExtension/update` | частично: запись без слота проверена, но без хука, который читает часть через `Of` раньше `writePart` (N1) |
| 4 | `TestAddOnPartExtension/posting` | да |
| 5 | `TestAddOnPartExtension/noBaseParts` | да |
| 6 | `TestAddOnPartExtension/fieldPolicy` | частично: нет ветки «читать можно, писать нельзя» (L1), нет перестановки строк при закрытом `line_no` (N2) |
| 7 | `TestAddOnPartExtension/rollback` | частично: `details.field` при FK без разбираемого `Detail` не проверен (N7) |
| 8 | `TestAddOnPartExtension/references` | да для поддерживаемых ссылок; вложенные составные ссылки должны отвергаться при объявлении (N5) |
| 9 | `filters` · `TestToFilterMetaIncludesAddedPartReference` · `exact-filters.spec.ts` | частично: нет конфликта префиксов двух частей базы (N3) |
| 10 | `TestAddOnPartExtension/legacy` | да |
| 11 | `TestAddOnPartExtension/metadata` | да |
| 12 | `TestGeneratorAddedPart` · `route-extensions.spec.ts` · `table-part-rows.spec.ts` | да (N4 отклонено, см. ниже) |
| 12a | `TestAddOnPartExtension/copy` | да |
| 13 | `TestCustomerOrderRecommendationsAutomotive` · `TestRecommendationValidate` | да |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | astra | blocker | executor_error | `internal/infrastructure/http/v1/auto_added_part.go:248` | Код базы записывает сохранённый документ без слота. Если хук, выполняющийся раньше `writePart` (например, `OnWrite` шапки надстройки), прочитает часть через `Of`, `Of` присоединит пустой срез. `writePart` примет его за явную очистку, и строки будут удалены | **Принято.** Подтверждено по коду: `Of` вызывает `AddedPartLines(..., true)`, а `writePart` читает строки из БД только при `!lines.IsValid()`. Мой вывод в `review-r1-lead.md`, что N13 соблюдено, был неверен: я проверил только запись без хуков |
| N2 | astra | major | executor_error | `auto_added_part.go:328` | `restrictedLineColumns` исключает `line_no` и у сохранённых строк. Перестановка строк при закрытом для записи `line_no` сохраняется, а у части базы даёт 403 | **Принято.** Подтверждено: `validateTablePartsWrite` (`field_masker.go:316`) пропускает служебные колонки только у новой строки (`!hasOld`), а у сопоставленной сравнивает и `line_no` |
| N3 | astra | major | executor_error | `internal/infrastructure/storage/postgres/document_repo/base.go:147` | Части базы `visitReasons` и `visit_reasons` дают одинаковый принимаемый префикс. `RegisterTablePart` молча оставляет первое сопоставление | **Принято.** Пример искусственный, но он нарушает решение N14 (префиксы уникальны в документе), а псевдоним добавлен в этом срезе. Нужна паника при конфликте в любом порядке регистрации |
| N4 | astra | major | executor_error | `frontend/lib/http-contracts.ts:113` | Полный ответ принимает документ без `recommendations` | **Отклонено.** Часть базы в том же ответе тоже необязательна: `frontend/configuration/trade/lib/generated/http-contract-schemas.ts:155` — `"goods": z.array(...).optional()`. `CustomerOrderResponseSchema` — общая схема detail и строк списка (`:103`). Спецификация требует для надстройки ту же семантику, что у базы. Что сервер отдаёт `[]`, доказывает `legacy`. Обязательные коллекции в полных ответах — изменение генератора для всех частей |
| N5 | astra | major | executor_error | `auto_added_part.go:79` | `checkAddedLine` ищет `entity.TypedRef` только на верхнем уровне типа поля. Структура-обёртка или `[]entity.TypedRef` проходят, и ссылка не попадает в поиск ссылок и план удаления | **Принято.** Спецификация запрещает составные ссылки, проверка неполна |
| N6 | astra | minor | spec_gap | `auto_added_part.go:103` | Поля с json-именами `skuCode` и `sku_code` и общим `db:"sku_code"` проходят регистрацию, а `INSERT` получает колонку дважды | **Принято** |
| N7 | astra | minor | executor_error | `internal/infrastructure/storage/postgres/document_repo/parts.go:277` | Без разбираемого `Detail` ответ берёт `details.field` из имени ограничения, не сверяя его с колонками строки | **Принято.** Возвращать только подтверждённое json-имя колонки, иначе не указывать поле |
| L1 | lead | minor | executor_error | `auto_added_part.go:307,310` | Ветка FLS «колонку можно читать, но нельзя писать» не покрыта тестом | **Принято.** Проверяется вместе с N2 |
| L2 | lead | minor | executor_error | `auto_added_part.go:193-197` | Отказ для ссылки на явно зарегистрированный документ (`customDocuments`) не покрыт | **Принято** |
| L3 | lead | nit | executor_error | `db/configuration/automotive/00004_automotive_customer_order_recommendations.sql` | Нет вводного комментария о назначении таблицы, как в `00001`–`00003` | **Принято** |
| L4 | lead | nit | executor_error | там же | Индексы `idx_customer_order_recommendations_*` не следуют соглашению `idx_<таблица>_<суффикс>`, как в `00001`, `00002` | **Принято** |

Все замечания Astra подтвердились по коду. Ни одно из них не нашёл Lead, и ни одно из замечаний Lead не нашла Astra.

## Ответ Astra на отклонённые
`astra-review-1-response.json`, 20 с. По N4 — `accept`. Astra согласилась, что базовая схема ответа тоже допускает отсутствие `goods` и что критерий 12 требует принимать `[]` и отвергать неверную строку, а обе проверки есть. Требование обязательного поля было её дополнением сверх спецификации. Остальные решения Lead не оспорены.

## Итог
На доработку: N1, N2, N3, N5, N6, N7, L1, L2, L3, L4 · Записано без доработки: N4 · Статус: rework
