# 003 — ревью, цикл 3

Gates: `gates-r3.log` · Покрытие: `coverage-r3.txt` · Diff: `diff-r3.patch`, дельта: `diff-r3-delta.patch` · Реализация: `lead-r3.md` · Astra: не участвовала

## Кто ревьюил
Sol и Astra тратят одну подписку Codex, и она исчерпана до 2026-12-02 09:31. По решению пользователя Lead закончил реализацию цикла 3 (поверх незавершённой работы Sol) и провёл ревью сам. **Независимого ревью второго вендора в этом цикле нет.** Lead проверяет работу, в которой участвовал. Поэтому каждое исправление принималось только при доказательстве откатом: исправление убиралось, и тест должен был упасть.

## Замечания цикла 2
| # | Тест | Откат исправления → результат |
|---|---|---|
| N1 | `fieldPolicy/application_id_on_new_rows/{POST,PUT}` | `IsTablePartEnvelopeField` вместо `line_id`/`line_no` → оба подтеста падают |
| N2 | `TestAddPartRejects/{shadowed_duplicate_column,shadowed_invalid_column}` | `reflect.VisibleFields` вместо общего обхода → оба падают |
| N3 | `TestAddPartRejects/{defined_compound_reference,slice_of_defined_compound_references}` | точное сравнение с `entity.TypedRef` → оба падают |
| N5 | `update/restore_inner_part_alongside_explicit_clear` · `posting/new_documents_do_not_restore_parts` | без вызова `inner.RestoreMissingParts` → первый падает. Второй сверяет, что трассировщик видит чтение части у `GetByID`, поэтому ноль у `Create`/`PostAndSave` не пуст по построению |
| N6 | `TestDefinitionRejectsPartAndDerivedPartFilterPrefixCollisions` | проверка была в цикле 2, тест закрепляет оба порядка |

## Код дельты
- `postgres.StructFieldsWithEmbedded` теперь общий обход полей для записи (`flattenFields`) и для проверки строки надстройки. Он меняет путь записи всех справочников и документов. Порядок полей, пропуск `db:""`/`db:"-"` и встроенных полей, спуск во встроенный указатель прежние. Это закреплено новым тестом `TestStructFieldsWithEmbeddedKeepsShadowedAndPointerFields` и подтверждено интеграционными тестами gates.
- Sol добавил сверх замечаний отказ для колонки на неэкспортируемом поле строки. Он нужен: `StructToMap` читает поле через `Interface()`, и запись такого поля упала бы паникой. Lead покрыл его тестом `TestAddPartRejects/unexported_column`.
- `docs/sdk/CHANGELOG.md`: добавлено правило префиксов в `Definition.Validate`. Оно касается всех документов, а не только надстроек.

## Новые замечания
| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| L5 | lead | minor | executor_error | `internal/infrastructure/http/v1/auto_added_part.go:94` | Отказ для колонки на неэкспортируемом поле не покрыт тестом | Исправлено Lead |
| L6 | lead | minor | executor_error | `internal/infrastructure/storage/postgres/struct_utils.go:115` | Общий обход полей записи без прямого теста: перекрытое поле и встроенный указатель | Исправлено Lead |
| L7 | lead | nit | executor_error | `docs/sdk/CHANGELOG.md` | Новое правило `Definition.Validate` для всех документов не описано | Исправлено Lead |

## Итог
Принятых `blocker`/`major` нет. Записано без доработки: N4 цикла 2 (`pre_existing`). Статус: approved после зелёных gates и согласия пользователя на коммит.
