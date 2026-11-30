## Сделано

- Реализовал `registry.ExtendPart`, `OfLine` и `OnWriteLine`. Платформа сохраняет реквизиты по `line_id` сразу после `SaveParts` в транзакции документа, применяет политики табличной части и маскирует значения источника при вводе на основании. [Регистрация и хуки](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/http/v1/auto_part_extension.go) · [Хранение](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/storage/postgres/document_repo/extended_parts.go)
- Объединил контракты шапки и строк. Форма сохраняет явный `null` для очистки реквизита и переносит редактируемые значения при копировании строк. [Слияние контрактов](/Users/alexandrbogatiuk/GolandProjects/metapus/frontend/lib/http-contracts.ts)
- В `automotive` добавил запрошенный артикул, его нормализованное значение и признак проверки применимости. Обновил SDK до `3.12.0` и документацию среза 4. [Модель](/Users/alexandrbogatiuk/GolandProjects/metapus/configurations/automotive/domain/documents/customer_order_automotive/goods.go) · [Миграция](/Users/alexandrbogatiuk/GolandProjects/metapus/db/configuration/automotive/00003_automotive_customer_order_goods.sql) · [Документация](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/systems/configuration-layers.md)

**Маршруты `customer_order` с контрактом расширения**

| Маршрут | Что расширено |
|---|---|
| `GET /document/customer-order/:id` | Ответ |
| `POST /document/customer-order` | Запрос и ответ |
| `PUT /document/customer-order/:id` | Запрос и ответ |
| `PUT /document/customer-order/:id/repost` | Запрос и ответ |
| `POST /document/customer-order/:id/post` | Ответ |
| `POST /document/customer-order/:id/unpost` | Ответ |
| `POST /document/customer-order/:id/deletion-mark` | Ответ при установке и снятии пометки |

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/infrastructure/http/v1` · `TestExtendPartRejects` | Проверяет причины паники для неверной цели, части, типа строки, имени надстройки, конфликтов JSON-имён и колонок базы, служебных колонок и другого расширения. Проверяет запреты `ref`, `calc`, `required`, голых ID, вложенных и встроенных структур, неверного snake_case, повторного расширения и повторного использования `E` для двух частей. Шапка и часть одной надстройки регистрируются вместе. |
| 2 | `./cmd/scaffold` · `TestDocumentLineExtension/create` | Создание и `GET` возвращают заполненную первую строку и нулевую вторую. В БД одна запись расширения с ID первой строки. При создании через Go-сервис хук получает два разных ненулевых ID, а `GET` возвращает вычисленные значения у соответствующих строк. |
| 3 | `./cmd/scaffold` · `TestDocumentLineExtension/update` | `PUT` сохраняет пропущенные поля известной строки и обновляет вторую. Чужой ID и отсутствие ID дают две новые пустые строки. Удалённая строка теряет запись расширения. `null` очищает строку, включая вычисляемое поле, и уменьшает число записей. Превышение `max` даёт 400. Пропуск `goods` сохраняет строки. |
| 4 | `./cmd/scaffold` · `TestDocumentLineExtension/posting` | Проведение, отмена, установка и снятие пометки сохраняют значения, число записей и счётчик хуков. `postImmediately`, `repost` и `PostAndSave` при `version > 1` записывают реквизиты и вызывают хук. |
| 5 | `./cmd/scaffold` · `TestDocumentLineExtension/fieldPolicy` | У документа с `Key=stock`, `Field=goods` и расширением только строки политика маскирует артикул. `PUT` с пустым значением возвращает 200 и сохраняет `oc-90` и `OC90` в БД. Новое скрытое значение даёт 403 при изменении, перепроведении и добавлении строки через `PUT` или `POST`. |
| 5a | `./internal/infrastructure/http/v1` · `TestBasisMasksExtensions` | Зарегистрированное правило `Basis` получает в `fill` исходные значения `Of` и `OfLine` при открытой политике и оба нулевых значения при скрытых полях шапки и строки. |
| 6 | `./cmd/scaffold` · `TestDocumentLineExtension/rollback` | Ошибки хука, `Validate`, `CHECK` и `UNIQUE` оставляют шапку, строки базы и записи расширения прежними. `CHECK` возвращает 400 без `details.field`, `UNIQUE` возвращает 409 с `goods.requestedArticle`. |
| 7 | `./cmd/scaffold` · `TestDocumentLineExtension/deleteMarked` | После установки пометки `DeleteMarked` возвращает `Deleted = 1`. Проверка по исходному `line_id` подтверждает физическое удаление записи расширения. |
| 8 | `./cmd/scaffold` · `TestDocumentLineExtension/legacy` | Документ, сохранённый до регистрации расширения, читается с нулевыми значениями. Пустые реквизиты не создают запись. Все 16 384 строки, требующие двух пачек вставки, сохраняются и читаются в исходном порядке. |
| 9 | `./cmd/scaffold` · `TestDocumentLineExtension/filters` · `./internal/metadata` · `TestToFilterMetaSkipsLineExtensionColumns` | Метаданные фильтров исключают `goods.requestedArticle`. Запрос с ним получает 400. Фильтр по `goods.qty` возвращает нужный документ. |
| 10 | `./internal/infrastructure/http/contracts` · `TestGeneratorPartExtension` · `frontend/tests/unit/route-extensions.spec.ts` · `frontend/tests/unit/table-part-rows.spec.ts` | Генератор выдаёт одну запись на маршрут для шапки и части, включая маршрут черновика на основании, и разворачивает `Optional[T]` в необязательное nullable-поле. Фронтенд объединяет поля базы и надстройки, отвергает лишние поля и расширение отсутствующей части, принимает ответ без части, сохраняет `null` при отправке и копирует редактируемые реквизиты по F9. |
| 11 | `./configurations/automotive/content` · `TestCustomerOrderGoodsAutomotive` · `./configurations/automotive/domain/documents/customer_order_automotive` · `TestNormalizeRequestedArticle` | На свежей базе заказ сохраняет VIN, `oc-90` и признак применимости, а `GET` возвращает `OC90`. Проведённые заказы с реквизитами и без них дают одинаковые движения с учётом собственного ID заказа. Контракты генерируются. Отдельно проверена нормализация пустого артикула и артикула с разделителями. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/...` и короткий Go-прогон пакетов из спецификации — прошли.
- `golangci-lint run ./internal/... ./configurations/... ./pkg/... ./cmd/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` и `make check-configurations` — прошли для всех четырёх конфигураций.
- `npx tsc --noEmit && npm run lint && npm run test:unit` — 225 тестов прошли. ESLint выдал существующее предупреждение о зависимости `basisSource` в `auto-form.tsx`.
- Интеграционная команда из спецификации с `-run 'Extension|Automotive'` — прошла на одноразовом PostgreSQL на порту `55432`.

## Отступления

- Общая интеграционная фикстура раньше читала только `METAPUS_TEST_DATABASE_DSN`. Добавил `METAPUS_TEST_ADMIN_DSN` как запасной источник, чтобы прямая команда из спецификации работала и для `scaffold`, и для `automotive`. [Тестовая фикстура](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/storage/postgres/testsupport/security.go)

## Вопросы к архитекторам

- Нет.