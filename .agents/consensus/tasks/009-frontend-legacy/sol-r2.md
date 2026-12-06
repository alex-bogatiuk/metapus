## Сделано

| Замечание | Изменение | Тест |
|---|---|---|
| N1 | Компилятор отчётов возвращает `VALIDATION_ERROR` с сообщением `report has no selectable fields` до сборки SQL. Поля `FilterOnly` исключены из выдачи. | `TestReportProjectionRequiresSelectableFields` |
| N2 | `AutoForm` проверяет `create` и `copy` до чтения источника и восстановления черновика копии. | `document-capabilities.spec.ts` · отказ с нулём GET и успешное создание копии |
| N3 | Страницы движений и связанных документов ждут метаданные, проверяют свой флаг и используют канонический `routePrefix`. | `document-capabilities.spec.ts` · разрешённый и запрещённый вход на обе страницы |
| N4 | Поля, кнопки и `handleSave` используют одно правило записи `update && (!posted \|\| repost)`. | `document-capabilities.spec.ts` · обе смешанные комбинации и успешный PUT на `/repost` |
| N5 | В форме аккаунта день сброса проверяется при месячной квоте. Для остальных политик запрос передаёт `resetDay: 1`. | `integrations.spec.ts` · пустой день у Alchemy, смена на dRPC и успешная запись |
| N7 | Сценарий вкладок вводит реквизит и уникальный ключ перед переключением. | `integrations.spec.ts` · имя восстановлено, ключ пуст, в `localStorage` и `sessionStorage` секрета нет |
| N8 | Сценарий успешной загрузки отпускает сводку в открытом списке. HTTP 500 проверяется отдельно. | `document-capabilities.spec.ts` · экспорт после загрузки и ровно один запрос HTML-документа |
| N9 | «Помеченные объекты» подписаны на `byName`. | `document-capabilities.spec.ts` · у раскрытой ссылки появляется кнопка и отправляется один запрос пометки |
| N10 | В `posting-engine.md` согласование по `Accept` описано для `batch-action-by-filter`. Для `batch-action` по ID указан JSON. | `TestBatchActionByFilterNegotiatesByAccept/selected IDs always return JSON` |

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./cmd/http-contracts` · `TestEveryServedDocumentDeclaresCapabilities` | В четырёх стеках набор HTTP-документов совпадает с `Documents()` и `CustomDocuments()`. Каждый документ содержит capabilities в сводке и деталях. |
| 2 | `frontend/tests/unit` · `document-capabilities.spec.ts` | Отсутствие ключа и `false` запрещают операцию. Для каждой массовой команды нужны флаги операции и маршрута текущего режима. |
| 3 | `frontend/tests` · `document-capabilities.spec.ts` | При задержке и HTTP 500 список сохраняет запрет команд и Insert/Delete. При успешной загрузке открытый список получает только объявленный экспорт. Прямой `/new` без `create` закрыт. Копия требует оба флага. Карточка без `update` доступна для чтения, обе смешанные комбинации для проведённой карточки запрещают запись, оба флага разрешают `/repost`. Движения и связи делают GET только при своём флаге и по каноническому пути. Казначейский вывод без `create` скрыт. Проверены запрет и появление пометки документа, создание и пометка справочника. |
| 4 | `./internal/infrastructure/reporting/compiler` · `TestDatasetMetaAlwaysCarriesAFieldTree`<br>`./cmd/http-contracts` · `TestEveryServedDatasetDeclaresAFieldTree` | Датасет из `FilterOnly` сериализует дерево как `[]`, обычный датасет даёт непустое дерево. Ключ присутствует как массив у всех зарегистрированных датасетов четырёх стеков. |
| 5 | `frontend/tests/unit` · `report-contracts.spec.ts`<br>`frontend/tests` · `report-money.spec.ts`<br>`./internal/infrastructure/reporting/compiler` · `TestReportProjectionRequiresSelectableFields` | Zod отклоняет пропуск и `null`, TypeScript требует поле. При `[]` выбор полей скрыт. POST передаёт пути по умолчанию, денежные суммы, группировка и экспорт проходят. Пустая выборка даёт HTTP 400 с проверенными кодом и сообщением. `FilterOnly` исключён из проекции. |
| 6 | `frontend/tests/unit` · `catalog-form-rules.spec.ts`<br>`frontend/tests` · `integrations.spec.ts` | Правила сохраняют сообщения у полей, TypeScript отклоняет `validate`. Проверены blur, фокус, блокировка записи и успешное исправление. Для аккаунта проверены создание, невалидная замена, сохранение прежних ключей, удаление, возврат к черновику без секрета и смена политики квоты. Для пула и аккаунта проверены сбой реестра, блокировка записи и восстановление после повтора. |
| 7 | `frontend/tests/unit` · `sse-fetch.spec.ts`<br>`frontend/tests` · `document-capabilities.spec.ts` | JSON, `text/plain` и ответ без заголовка отклоняются без событий. SSE с `charset` разбирает три события. После ошибки формата блокировка массовой команды снимается и повтор проходит. |
| 8 | `frontend/tests/unit` · `document-capabilities.spec.ts` · `@ts-expect-error` | `batchActionByFilter` отсутствует в типах фабрики документов и API хука массовых действий. |
| 9 | `./internal/infrastructure/http/v1/handlers` · `TestBatchActionByFilterNegotiatesByAccept` | Фильтр отдаёт JSON без точного `Accept: text/event-stream` и событие `completed` при точном значении. Счётчики совпадают для одного набора документов. Запрос по ID отдаёт JSON даже с SSE-заголовком. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- Go-тесты архитектуры, HTTP, отчётности и `./cmd/http-contracts` — прошли.
- `golangci-lint run` для пакетов из спецификации — 0 замечаний. `go run ./cmd/http-contracts -check` — прошёл.
- `npx tsc --noEmit && npm run lint && npm run test:unit` — прошли, **241 unit-тест**.
- `make check-configurations` — прошёл для всех четырёх стеков.
- Playwright по списку `e2e` на порту **3199** — **54 сценария прошли**. Дополнительно прошли **12 сценариев** `save-return.spec.ts`. Chromium запускался в локальном Docker с production-сборкой `crypto`.
- Фронтенд возвращён в `none`. Diff для `frontend/next-env.d.ts` пуст.

## Отступления

- Нет. Сценарии добавлены в файлы, уже перечисленные в `e2e`.

## Вопросы к архитекторам

- Нет.