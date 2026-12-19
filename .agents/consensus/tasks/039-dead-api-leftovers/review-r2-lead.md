# Ревью Lead, цикл 2

Gates зелёные, покрытие изменённых строк полное. Дельта — только `internal/architecture/json_duration_test.go` и `docs/sdk/CHANGELOG.md`.

- N1: JSON-структура — только при теге, отличном от `-`; подтест «JSON tags»: `ProcessConfig` с `Token json:"-"` не нарушение, `Payload` — нарушение. ✓
- N2: `checkDurationStruct` рекурсивно передаёт `inJSON` во вложенные анонимные структуры через `containsDuration(... visitStruct)`; подтест «nested structs» — указатель, срез, массив, ключ и значение map, generic, вложенная со своим тегом (`Once`, одно сообщение), `json:"-"`, неэкспортируемое, `func`, `chan` — исключены. ✓
- N3: маркеры ищутся по `*ast.Ident`; комментарий, строка и `FormatDurationAsNanoExample` не срабатывают, все вхождения с точными строками. ✓
- N4: `_ "time"` пропускается, все алиасы и dot-импорт учтены; встроенный неэкспортируемый generic без json-имени — нарушение, с именем (`named`) — нет; `require.NotZero(checkedFiles)`. ✓
- N5: формулировки CHANGELOG по предложению. ✓

Замечаний нет.
