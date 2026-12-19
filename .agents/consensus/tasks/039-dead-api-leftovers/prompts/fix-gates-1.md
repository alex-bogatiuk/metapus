Gates цикла 1 красные: `golangci-lint` — `internal/core/json/json_test.go:74:4: ST1011: var WaitSec is of type time.Duration; don't use unit-specific suffix "Sec"` (полный лог — `.agents/consensus/tasks/039-dead-api-leftovers/gates-r1.log`).

Кроме того, спецификация пересмотрена в разделе D (статус agreed, раунд 2): в Go 1.27 опции тега `format:` в `encoding/json/v2` нет, а включать её подделкой внутреннего маркера `ExperimentalSupportFormatTag` нельзя. Перечитай `.agents/consensus/tasks/039-dead-api-leftovers/spec.md`: раздел «D», таблицу файлов, критерии D1–D5 и раздел «Документация». Кратко, что изменилось:
- из `internal/core/json/json.go` убрать `formatTagOption` и маркер; `defaultOpts` без опций; ни одного `format:` в коде;
- с `NetworkPolicy`, `ExternalResourcePolicy`, `ExternalResourceCapabilities` снять все json-теги; `NetworkRuntimeStatus` и типы его элементов не трогать; `TestNetworkPolicyDurationsUseISO8601` заменить на `TestNetworkPolicyIsNotAJSONModel` (D5);
- тесты D1, D2 — по новой редакции (без формата ошибка, секунды числом в `int64` проходят);
- архитектурный тест: проверять только экспортируемые поля, рекурсивно обходить тип (указатель, срез, массив, ключ и значение map, аргументы generic), запретить `ExperimentalSupportFormatTag` и `FormatDurationAsNano` по всему основному модулю (D3, D4);
- `docs/reference/json-contracts.md`, комментарий пакета `json` и пункт CHANGELOG 10.0.0 о длительностях — по разделу «Документация», без упоминаний `format:`.

Обнови отчёт `sol-r1.md` под новую матрицу критериев.
