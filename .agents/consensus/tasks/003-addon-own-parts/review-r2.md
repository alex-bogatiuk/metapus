# 003 — ревью, цикл 2

Gates: зелёные, 11 шагов (`gates-r2.log`) · Интеграционные: зелёные (`integration-r2.log`) · Покрытие: 61 из 601 изменённой строки без покрытия (`coverage-r2.txt`) · Diff: `diff-r2.patch`, дельта: `diff-r2-delta.patch` · Ревью Lead: `review-r2-lead.md` · Astra: `astra-review-2.json`, вердикт `rework`

Первый вызов Astra прервал лимит Codex в 02:49. Та же сессия продолжила ревью после сброса, в 07:28.

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestAddPartRejects` · `TestRegisterTablePartRejectsConflictingPrefixes` | частично: нет отказов для встроенного поля, повторяющего колонку внешнего (N2), для типа, определённого поверх `TypedRef` (N3), и для конфликта `Parts` с `DerivedParts` в `Definition.Validate` (N6) |
| 3, 4 | `update/{Update,PostAndSave,UpdateAndRepost}` · `posting` | частично: на документе одна собственная часть; цепочка восстановления нескольких частей и отсутствие восстановления у нового документа не проверены (N5) |
| 6 | `fieldPolicy` | частично: колонка `id` строки надстройки освобождена от FLS у новой строки (N1) |
| 2, 5, 7, 8–13, 12a | — | да; замечания N7, L1–L4 цикла 1 закрыты |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | astra | major | executor_error | `internal/infrastructure/http/v1/auto_added_part.go:335` | `IsTablePartEnvelopeField` освобождает `id` у новой строки надстройки, хотя ключ её строки — `line_id`, а прикладная колонка `id` (строка, `json:"id"`) объявлению не запрещена | **Принято.** Подтверждено по коду `checkAddedLine`: `db:"id" json:"id"` со строковым типом проходит. Служебные колонки части надстройки — только `line_id` и `line_no` |
| N2 | astra | major | executor_error | `auto_added_part.go:81` | Повтор колонок проверяется по `reflect.VisibleFields`, а запись (`StructToMap`) обходит все встроенные поля. Перекрытое встроенное поле с тем же `db` не видно проверке | **Принято.** Подтверждено опытом: `VisibleFields` для `Out{SKU db:"sku"; In{SKU db:"sku"}}` вернул только `SKU [0]` и `In [1]` |
| N3 | astra | major | executor_error | `auto_added_part.go:132` | `type Link entity.TypedRef` проходит проверку составных ссылок | **Принято** |
| N4 | astra | major | pre_existing | `internal/core/security/field_masker.go:354` | Прямой вызов Go-сервиса для части базы сверяет под FLS `LineNo` модели, а хранилище потом перенумеровывает строки | **Записано как `pre_existing`, без доработки.** Причину указала сама Astra: порядок операций был в `HEAD`. Для части надстройки номер присваивается до проверки (`writePart`). Исправление меняет общий путь записи частей базы и в срез не входит |
| N5 | astra | minor | tooling_gap | `cmd/scaffold/added_part_integration_test.go:365` | Тесты не заметят потерю цепочки `inner.RestoreMissingParts` при двух собственных частях и лишнее восстановление у нового документа | **Принято** |
| N6 | astra | minor | tooling_gap | `internal/infrastructure/storage/postgres/document_repo/parts_test.go:36` | Конфликт префиксов `Parts` с `DerivedParts` в `Definition.Validate` не закреплён тестом | **Принято** |

Ни одного из этих замечаний Lead не нашёл: в `review-r2-lead.md` новых замечаний нет.

## Итог
На доработку: N1, N2, N3, N5, N6 · Записано без доработки: N4 (`pre_existing`) · Статус: rework, цикл 3 из 3
