## Сделано

- Списки, формы документов, казначейство и «Помеченные объекты» разрешают операции только при явном `true` в capabilities. Массовое действие дополнительно требует разрешения для маршрута выбранного режима.
- `ReportMeta.availableFields` теперь обязательный массив. Пустое дерево сериализуется как `[]` и скрывает выбор полей. HTTP-контракты перегенерированы.
- Контрагент, правило автоматизации, пул и аккаунт интеграции используют `fieldRules`. Ошибки отображаются у полей. Ключи интеграций остаются в локальном состоянии компонента.
- Фронтенд выполняет массовые действия по фильтру через SSE. Сервер выбирает формат по точному значению `Accept`. Обновлена документация отчётов, проведения, метаданных и форм.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./cmd/http-contracts` · `TestEveryServedDocumentDeclaresCapabilities` | В `none`, `crypto`, `trade`, `automotive` список документов совпадает со стандартными и custom-регистрациями. У каждого документа сводка и карточка содержат одинаковые capabilities. Стеки с документами дают непустой список. |
| 2 | `frontend/tests/unit` · `document-capabilities.spec.ts` | `false` и отсутствие ключа запрещают операцию. `true` разрешает только свой ключ. Для каждой массовой команды нужен флаг операции и флаг маршрута текущего режима. |
| 3 | `frontend/tests` · `document-capabilities.spec.ts` | При задержке и сбое сводки нет контекстных команд, Insert и Delete не действуют, запросов операций нет. После загрузки доступен объявленный экспорт. Прямой `/new` закрыт, проведённая и непроведённая карточки доступны для чтения. Создание казначейского вывода скрыто. В «Помеченных объектах» запрос пометки отправляется только для справочника, создание справочника проходит. |
| 4 | `./internal/infrastructure/reporting/compiler` · `TestDatasetMetaAlwaysCarriesAFieldTree`<br>`./cmd/http-contracts` · `TestEveryServedDatasetDeclaresAFieldTree` | Датасет из `FilterOnly` даёт ненулевой пустой срез и JSON `[]`, обычный датасет даёт непустое дерево. Метаданные каждого зарегистрированного датасета четырёх стеков содержат массив. |
| 5 | `frontend/tests/unit` · `report-contracts.spec.ts`<br>`frontend/tests` · `report-money.spec.ts` | Zod отклоняет пропуск и `null`, TypeScript требует поле. POST передаёт пути по умолчанию. Денежная точность, группировка и экспорт проходят. При `[]` выбор полей скрыт, отчёт формируется. |
| 6 | `frontend/tests/unit` · `catalog-form-rules.spec.ts`<br>`frontend/tests` · `integrations.spec.ts` | Правила сохраняют сообщения и привязывают их к полям, TypeScript отклоняет `validate`. Браузер проверяет blur, фокус после submit, отсутствие записи при ошибке и успешную запись после исправления. Для аккаунта проверены создание, невалидная замена, сохранение прежних ключей, явное удаление и отсутствие секретов в хранилищах. Для пула и аккаунта проверены блокировка при сбое реестра и запись после повтора. |
| 7 | `frontend/tests/unit` · `sse-fetch.spec.ts`<br>`frontend/tests` · `document-capabilities.spec.ts` · `filter batch reports a format error and releases the operation for retry` | Ответы JSON, `text/plain` и без заголовка отклоняются без событий. SSE с `charset` разбирает `started`, `progress`, `completed`. Браузер видит ошибку формата и проверяет, что команда заблокирована во время запроса и снова доступна после ошибки. |
| 8 | `frontend/tests/unit` · `document-capabilities.spec.ts` · `@ts-expect-error` | `batchActionByFilter` отсутствует в типах фабрики документов и `api` хука массовых действий. |
| 9 | `./internal/infrastructure/http/v1/handlers` · `TestBatchActionByFilterNegotiatesByAccept` | Без `Accept`, с JSON и со списком типов возвращается `BatchActionResponse`. При точном `text/event-stream` приходит `completed`. Для одного набора документов совпадают `total`, `success` и `failed`. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/...` и `go test -short ./internal/infrastructure/http/... ./internal/infrastructure/reporting/... ./internal/domain/reports/...` — прошли.
- `go test ./cmd/http-contracts`, `golangci-lint run` для затронутых пакетов и `go run ./cmd/http-contracts -check` — прошли.
- `npx tsc --noEmit && npm run lint && npm run test:unit` — прошли. **241 unit-тест**, одно существующее предупреждение ESLint о зависимости `basisSource`.
- `make check-configurations` — прошёл для всех четырёх стеков.
- Playwright по списку `e2e` на порту **3199** — **41 сценарий прошёл**. Chromium запущен в локальном Docker с production-сборкой `crypto`, поскольку sandbox macOS блокировал его запуск. После прогона выполнено `npm run configure -- none`. Diff для `frontend/next-env.d.ts` пуст.

## Отступления

- Сценарии контрагента и правила автоматизации добавлены в `integrations.spec.ts`, который уже включён в `e2e`. Sandbox запрещает запись в `.agents/`.
- В сводной таблице спецификации дерево названо непустым. Реализация допускает `[]` согласно пункту 2 и критериям 4–5.

## Вопросы к архитекторам

- Нет.