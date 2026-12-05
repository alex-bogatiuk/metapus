Ревью цикла 1 задачи `.agents/consensus/tasks/008-dead-code/spec.md` приняло четыре замечания; сводка — `.agents/consensus/tasks/008-dead-code/review-r1.md`. Исправь их в рабочем дереве (там твоя реализация цикла 1 и правки Lead в `cmd/integration-test`, их не трогай) и закончи отчётом в формате `sol-r1.md`: матрица критериев и что изменилось по каждому замечанию. Стадия MVP: без слоёв совместимости; `.agents/` не трогай.

1. **N3.** `ExportListRequest.Filter` и `BatchActionByFilterRequest.Filter` (`internal/infrastructure/http/v1/dto/export.go`, `document_operations.go`) объявлены как `json.RawMessage`. Поэтому генератор публикует `filter?: JsonValue`, и Zod-схемы фронта принимают элемент с `scale`, на который сервер отвечает 400.
   - Объяви поле как `[]filter.Item`: тот же тип, что генератор уже публикует как `FilterItemInput` (см. `advancedFilters`). Отсутствующее поле и `null` должны оставаться допустимыми.
   - Тело запроса в обоих обработчиках разбирай целиком через `jsoncodec.DecodeRequestPreserveNumbers`: строго, с сохранением числовых литералов и с проверкой `binding`. Ручной второй разбор `req.Filter` удали.
   - Перегенерируй контракты (`go run ./cmd/http-contracts`).
   - Тесты: `TestFilterBodiesRejectUnknownItemKeys` остаётся зелёным, в том числе точное значение количества доходит до сервиса. На сгенерированных схемах обоих запросов (unit-тест фронта) тело с `scale` в элементе отвергается, а точная строковая величина принимается.
2. **N2.** В `Payment` Go SDK (`sdk/go/metapus/types.go`) и TS SDK (`sdk/typescript/src/index.ts`) добавь строковые `feeAmount` и `netAmount`: OpenAPI требует их, маппер их отдаёт. Go: разбор разных ненулевых сумм из JSON. TS: чтение обоих полей из `invoice.payments` в проверяемом компилятором файле.
3. **L1.** В TS SDK `eventKind` объяви объединением `"native_value" | "contract_log" | "internal_value"`, как в OpenAPI. Проверка компилятором: присваивание другой строки — `@ts-expect-error`.
4. **N4.** `frontend/types/report-meta.ts:4`: источник типа — `contract.ReportMeta` из `internal/domain/reports/contract`.

Прогони проверки из спецификации, `(cd sdk/go && go test ./...)`, `(cd sdk/typescript && npm test)`, фронтенд typecheck и unit, `go run ./cmd/http-contracts -check`.
