## Сделано

- Добавил `registry.AddPart[T, L]` и `AddedPart.Of` / `OnWrite` в SDK 3.13.0. Строки надстройки используют общее хранилище табличных частей и транзакцию документа. [Регистрация](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/http/v1/auto_added_part.go) · [Хранилище](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/storage/postgres/document_repo/parts.go)
- Подключил собственные части к метаданным, форме, FLS, фильтрам, поиску ссылок и удалению помеченных. Обновил генератор и слияние HTTP-контрактов. [Генератор](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/http/v1/extension_contracts.go) · [Фронтенд](/Users/alexandrbogatiuk/GolandProjects/metapus/frontend/lib/http-contracts.ts)
- Добавил вкладку «Рекомендации» в заказ покупателя `automotive` и миграцию `00004`. Обновил документацию этапа B и changelog SDK. [Регистрация `automotive`](/Users/alexandrbogatiuk/GolandProjects/metapus/configurations/automotive/content/register.go) · [Миграция](/Users/alexandrbogatiuk/GolandProjects/metapus/db/configuration/automotive/00004_automotive_customer_order_recommendations.sql) · [Этап B](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/systems/configuration-layers.md) · [Архитектура `automotive`](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/automotive/architecture.md) · [Changelog SDK](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/sdk/CHANGELOG.md)

Контракты расширены для `POST /document/<route>`, `GET` и `PUT /document/<route>/:id`, `PUT /document/<route>/:id/repost`, `POST /document/<route>/:id/{post,unpost,deletion-mark}` и `GET /document/<route>/based-on/<source>/:id` при зарегистрированном правиле основания.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/infrastructure/http/v1` · `TestAddPartRejects` | Причины паник проверены для неверной цели, имени владельца и ключа, конфликтов JSON-имён и префиксов фильтра, совпадения физических таблиц в обоих порядках регистрации, длины имени таблицы, неверных полей строки и ссылок, повторного типа `L`. Приняты ссылка по псевдониму справочника, две разные части одной надстройки и совместная регистрация шапки, реквизитов строк базы и собственной части. |
| 2 | `./cmd/scaffold` · `TestAddOnPartExtension/create` | `POST` и повторный `GET` возвращают две строки с идентификаторами, номерами, представлением ссылки, результатом хука и независимой формулой. Строки сверяются с БД. При создании через Go хук получает уже выданные `line_id`. |
| 3 | `./cmd/scaffold` · `TestAddOnPartExtension/update` | Пропуск и `null` сохраняют строки. Свой `lineId` сохраняет идентификатор и read-only значение до пересчёта. Чужой и отсутствующий `lineId` дают новые строки. Удаление строки и очистка через `[]` проверены в БД, ошибка `binding` даёт 400, формула пересчитывается в `PUT` и повторном `GET`. Через Go проверены отсутствующий слот и явно пустой срез. |
| 4 | `./cmd/scaffold` · `TestAddOnPartExtension/posting` | При проведении, отмене и установке или снятии пометки совпадают строки и счётчик хука. `postImmediately`, `PostAndSave` сохранённого черновика с `version > 1` и `PUT /:id/repost` сохраняют изменения части. |
| 5 | `./cmd/scaffold` · `TestAddOnPartExtension/noBaseParts` | У документа без частей базы работают `POST`, `GET`, `PUT` и вкладка в `GET /meta/:name`. |
| 6 | `./cmd/scaffold` · `TestAddOnPartExtension/fieldPolicy` | Политика для `visit_note` обнуляет значение в ответе и при вводе на основании. Ноль из формы восстанавливается из БД. Новое скрытое значение даёт 403 при изменении существующей строки и добавлении строки через `POST` или `PUT`. `List` и `ListIDs` отклоняют фильтр по скрытой колонке с обоими префиксами и принимают фильтр по соседней разрешённой. |
| 7 | `./cmd/scaffold` · `TestAddOnPartExtension/rollback` | Ошибки хука, `Validate` и `CHECK` части базы или надстройки дают 400. Именованный FK возвращает `INVALID_REFERENCE` с `details.field = "visitReasons.suggestedItemId"`. При ошибке перепроведения версия, шапка, части, реквизиты строк базы и движения совпадают с состоянием до запроса. |
| 8 | `./cmd/scaffold` · `TestAddOnPartExtension/references` | Две строки со ссылкой дают одного владельца и путь `visitReasons.itemId`. `live_reference` блокирует удаление элемента при живом документе. После пометки документа оба объекта удаляются одной операцией, строки части исчезают. |
| 9 | `./cmd/scaffold` · `TestAddOnPartExtension/filters` · `./internal/metadata` · `TestToFilterMetaIncludesAddedPartReference` · `frontend/tests/unit/exact-filters.spec.ts` | Метаданные дают `visitReasons.itemId` в группе части, `buildFilterItems` формирует `visit_reasons.item_id`. Точные наборы для `eq`, `neq`, `null`, `not_null` совпадают с частью базы на пустой, заполненной и смешанной частях. Проверены оба префикса и `suggested_item_id`. |
| 10 | `./cmd/scaffold` · `TestAddOnPartExtension/legacy` | Документ, записанный до регистрации, читается с `[]`. Запись сверх лимита одной пачки возвращает все строки в порядке `line_no`. |
| 11 | `./cmd/scaffold` · `TestAddOnPartExtension/metadata` | `NewRouter` собирает метаданные. HTTP отдаёт часть после базовой, с подписью, колонками и `referenceType`. `SQLTable` проверяется в реестре. Необъявленная коллекция базы вызывает панику при сборке. |
| 12 | `./internal/infrastructure/http/contracts` · `TestGeneratorAddedPart` · `frontend/tests/unit/route-extensions.spec.ts` · `frontend/tests/unit/table-part-rows.spec.ts` | Генератор выдаёт одну запись на маршрут для шапки, реквизитов строк базы и собственной части. Форма получает поля части, проецирует и копирует строки. Схемы принимают detail с `[]`, ответ проведения и строки списка без коллекции. Лишнее поле запроса, неверная форма строки ответа и необъявленная часть отвергаются. |
| 12a | `./cmd/scaffold` · `TestAddOnPartExtension/copy` | `POST` без ID шапки, но с `lineId` источника, выдаёт копии новые идентификаторы. Содержимое и идентификаторы строк источника совпадают с исходными. |
| 13 | `./configurations/automotive/content` · `TestCustomerOrderRecommendationsAutomotive` · `./configurations/automotive/domain/documents/customer_order_automotive` · `TestRecommendationValidate` | На свежей базе сохраняются VIN, реквизиты товарной строки и три варианта рекомендации. Пустая строка даёт 400. Проверены обрезка пробелов, запрет отрицательного количества, совпадение движений заказов с рекомендациями и без них, генерация контрактов. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/...` — прошла.
- `go test -short ./internal/infrastructure/... ./internal/metadata/... ./internal/core/... ./configurations/automotive/... ./pkg/sdk/...` — прошла.
- `golangci-lint run ./internal/... ./configurations/... ./pkg/... ./cmd/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — прошла для всех четырёх конфигураций.
- `cd frontend && npx tsc --noEmit && npm run lint && npm run test:unit` — прошла, 228 тестов. ESLint выдал существующее предупреждение о зависимости `basisSource` в `auto-form.tsx`.
- `go test -tags integration -p=1 -count=1 -v -run 'Extension|Automotive' ./cmd/scaffold/... ./configurations/automotive/...` — прошла на PostgreSQL `localhost:55432`.
- `make check-configurations` и `git diff --check` — прошли.

## Отступления

- Нет.

## Вопросы к архитекторам

- Нет.