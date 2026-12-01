# 003 — реализация цикла 3 (Sol, затем Lead)

Sol начал доработку по `prompts/rework-2.md` и через 350 с упёрся в лимит Codex (сброс 2026-12-02 09:31). По решению пользователя цикл закончил Lead. Sol успел изменить код и тесты по всем пунктам, но отчёта и прогона не было. Lead прочитал каждое изменение, проверил его откатом исправления и прогнал проверки.

| Замечание | Изменение (автор) | Тест | Падает без исправления |
|---|---|---|---|
| N1 | `checkAddedLineWrite` освобождает у новой строки надстройки только `line_id` и `line_no` (Sol) | `fieldPolicy/application_id_on_new_rows/{POST,PUT}` — 403, `details.field = "visitAdvice.id"` | да: с `IsTablePartEnvelopeField` оба подтеста падают |
| N2 | `postgres.StructFieldsWithEmbedded` — общий обход полей для `flattenFields` (запись) и `checkAddedLine`, без потери перекрытых полей. Колонка на неэкспортируемом поле — отказ (Sol) | `TestAddPartRejects/{shadowed_duplicate_column,shadowed_invalid_column}` | да: с `reflect.VisibleFields` оба падают |
| N3 | Составная ссылка — структура, в которую преобразуется `entity.TypedRef` (Sol) | `TestAddPartRejects/{defined_compound_reference,slice_of_defined_compound_references}` | да: с точным сравнением типа оба падают |
| N5 | На `visitOrder` вторая собственная часть `visitAdvice`, зарегистрированная первой (внутренний слой `AddedPartStore`) (Sol) | `update/restore_inner_part_alongside_explicit_clear`; `posting/new_documents_do_not_restore_parts/{Create,PostAndSave}` (счётчик `SELECT` через трассировщик pgx) | да: без вызова `inner.RestoreMissingParts` первый падает |
| N6 | — (проверка уже была в цикле 2) (Sol) | `TestDefinitionRejectsPartAndDerivedPartFilterPrefixCollisions`, оба порядка | — |

`flattenFields` переписан поверх нового обхода. Порядок полей и правила пропуска (`db` пустой или `-`, встроенное поле) прежние, поэтому запись частей базы и справочников не меняется. Это подтверждают зелёные интеграционные тесты в gates.

Проверки: `gates-r3.log`.
