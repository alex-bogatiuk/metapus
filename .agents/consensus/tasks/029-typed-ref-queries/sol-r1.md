## Сделано

Реализован срез **029 — Typed Ref Queries**, редакция 3. Изменения оставлены в рабочем дереве без коммита и смены ветки.

- `internal/domain/filter`, `internal/infrastructure/storage/postgres/filter` — разбор пар и видов ссылок, проверка значений, SQL-сравнение парами, обработка пустых значений и кванторов табличных частей.
- `internal/domain/typed_refs.go`, `filter_fields.go`, `read_metadata.go` — получение допустимых типов из описания, привязанного при `Compose`, с учётом владельца и части.
- Сервисы, базовые репозитории и HTTP-обработчики — проверка прав, сортировки, отборов списка, выгрузки и массовых действий.
- `internal/domain/reports`, `internal/infrastructure/reporting/compiler` — регистрация `TypeTypedRef`, проекция, псевдонимы, отборы, группировка, представления и выгрузка.
- `readaccess`, `authorized_read.go`, `ref_resolver_repo.go` — пакетное разрешение представлений с сохранением RLS, FLS и CEL.
- `automation/reporting/generator.go` — авторизованное разрешение представлений и одинаковая семантика группировки сохранённого варианта при ручной и плановой выгрузке.
- `frontend/components/shared`, `frontend/lib`, `useReportPage.ts` — виджет отбора, восстановление состояния, Alt+F, группировка по паре, ссылки в отчётах и нейтральное отображение недоступных целей.
- HTTP-контракты перегенерированы. Версия SDK поднята до `6.1.0`.
- Обновлены `docs/systems/filtering.md`, `docs/systems/reporting-system.md`, `docs/sdk/CHANGELOG.md`.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/domain/filter` · `TestResolveTypedRef` | Пары Go и JSON, массивы `in`/`nin`, неполные и нулевые пары, неверный UUID, лишние ключи, чужой тип, запрещённые операторы. Проверены ограничения `RefTypeValue` и прежнее поведение пустых массивов остальных видов. |
| 2 | `./internal/infrastructure/storage/postgres/filter` · `TestTypedRefConditions` | Точный SQL и аргументы для положительных, отрицательных и nullary-операторов шапки и части. Ошибки значений, включая деньги, количество и сырые суммы, дают 400 с `details.field`. Неизвестный вид и непривязанное описание дают 500. |
| 3 | `./internal/infrastructure/http/v1` · `TestTypedRefListFilter/document` | HTTP-список документов с одинаковыми UUID разных видов, перекрёстными парами и пустыми значениями. Проверены все операторы шапки и кванторы частей без строк, с пустыми, смешанными, совпадающими и несовпадающими строками. |
| 4 | `./internal/infrastructure/http/v1` · `TestTypedRefListFilter/catalog` | HTTP-список справочника проверяет точный состав выборки по паре, массиву пар, виду, отрицательным операторам и заполненности. |
| 5 | `./internal/infrastructure/http/v1` · `TestTypedRefListFilter/rejects` | Список, XLSX и массовое действие возвращают 400 с именем поля для запрещённой сортировки, физического ID, неверного значения и вложенного составного поля. После отказов версии и пометки удаления документов не изменены. |
| 6 | `./internal/infrastructure/http/v1` · `TestTypedRefListFilterPolicy` | Неадминистративный пользователь, раздельные политики шапки и строки, оба префикса части, обычное `basis_type`. Проверены 403 во всех трёх путях. При скрытой RLS цели документ и пара доступны без `targetDisplay`. После предоставления доступа представление появляется. |
| 7 | `./internal/infrastructure/http/v1` · `TestTypedRefFilterSurfaces` | Открывается фактический XLSX, сравниваются номера документов. Сохранённое представление читается из БД с тем же JSON и той же выборкой. Массовое действие изменяет ровно отобранные документы. |
| 8 | `./internal/metadata` · `TestTypedRefFilterMeta` | Метаданные шапки и части содержат `typed_ref` и варианты с именем, подписью, категорией и маршрутом. Составное поле за обычной ссылкой исключено из `refFields`. |
| 9 | `./internal/configuration` · `TestTypedRefFilterFieldsResolved` | Реальный репозиторий создан до `Compose`. Обычное поле работает без привязки, составное возвращает 500. Проверены оба порядка регистрации, повторная сборка и разные списки допустимых типов одноимённых полей шапки и строки. |
| 10 | `./internal/infrastructure/reporting/compiler` · `TestTypedRefDatasetValidation` | Проверены ошибки регистрации из спецификации, включая недопустимые свойства, источник, права, физические колонки, коллизии имён, псевдонимов и параметров. Повторная сборка сохраняет исходные `RefEntities`. |
| 11 | `./internal/infrastructure/reporting/compiler` · `TestTypedRefReport/target`, `TestTypedRefReport/targetsettlementDoc` | Оба варианта имени проверяют HTTP-ответ с парой и представлением, отсутствие служебных колонок, конкретный состав каждой выборки, SQL-группировку и итоги. Проверены отказы параметров и сортировки, CSV с соседними деталями одной пары и XLSX с отдельными группами одинаковой подписи. |
| 12 | `./internal/infrastructure/reporting/compiler` · `TestTypedRefReportAccess` | Две недоступные цели одного вида образуют разные группы с нейтральными подписями. Доступная цель получает полное представление. FLS логического поля запрещает выбор и синтетический отбор. Физические имена отклоняются. |
| 13 | `./internal/infrastructure/automation/reporting` · `TestTypedRefScheduledReport` | Сохранённый вариант с парой и группировкой, две детали одной пары. Файл `GenerateAndStore` сравнивается с HTTP-XLSX, включая детализацию, подписи и итоги. После отзыва права подписи нейтральные. Отсутствие reader даёт 500. |
| 14 | `./internal/infrastructure/reporting/compiler` · `TestTypedRefResolveBatches` и `./internal/infrastructure/storage/postgres` · `TestAuthorizedReadIDBatches` | Дедупликация между колонками, количество вызовов по видам и пакетам. Трассировка pgx проверяет `ANY($n::uuid[])`, массив ID, размеры 1000 и 1001, отсутствие предпросмотра и сумм, действие RLS, FLS и CEL. |
| 15 | `frontend/tests/unit/typed-ref-filter.spec.ts` · `pairs and lists survive views and variant switches`, `picker, type change, lists, emptiness and Alt+F`, `report keeps the output alias and groups by pair` | Схемы пары и массива, сохранённое представление, `__advancedState`, восстановление синтетического ключа, смена вида, операторы, Alt+F, сохранение Alias и разные группы одинаковой подписи. Проверены пустая, доступная и недоступная ячейки. Дополнительно выполнена проверка реального компонента в локальном DOM. |
| 16 | `frontend/tests/typed-ref-filter.spec.ts` · `typed filter saves the pair and restores it after a type change`, `report links to the typed object and switches saved variants` | Сценарии написаны для проверки отправляемых запросов, сохранения и повторного открытия представления, ссылки отчёта и переключения вариантов. **Запуск Chromium заблокирован окружением. Браузерное прохождение не подтверждено.** |
| 17 | `./internal/infrastructure/storage/postgres/catalog_repo` · `TestTypedRefRoundTrip`, `./internal/infrastructure/http/v1` · `TestTypedRefOverHTTP`, `./internal/infrastructure/automation/reporting` · `TestScheduledReportAppliesSavedVariant`, `./pkg/sdk` · `TestCompatible` и существующие наборы | Устаревшие ожидания запрета составного отбора заменены проверками нового среза. Сохранены запреты физического ID и сортировки. Обновлены ожидания группировки воркера и границы совместимости SDK. Существующие серверные и frontend unit-тесты проходят. |

## Проверки

| Команда | Результат |
|---|---|
| `go build ./...` | ✅ |
| `go vet ./...` | ✅ |
| `go vet -tags integration ./...` | ✅ |
| `go test -short ./internal/architecture/...` | ✅ |
| `go test -short ./internal/domain/... ./internal/infrastructure/storage/postgres/... ./internal/infrastructure/reporting/... ./internal/metadata/... ./internal/configuration/... ./pkg/sdk/...` | ✅ |
| `golangci-lint run ./...` | ✅ 0 замечаний |
| `go run ./cmd/http-contracts -check` | ✅ |
| `make check-configurations` | ✅ `none`, `crypto`, `trade`, `automotive` |
| `go run ./cmd/integration-test $(cat .agents/consensus/tasks/029-typed-ref-queries/integration)` | ✅ 24 пакета с тестами, одноразовый PostgreSQL `localhost:55432`, указанный `METAPUS_TEST_ADMIN_DSN` |
| `cd frontend && npx tsc --noEmit` | ✅ |
| `cd frontend && npm run lint` | ✅ |
| `cd frontend && npm run test:unit -- --workers=1 --reporter=line` | ✅ 261 тест |
| Playwright с аргументами файла `e2e` и `--list` | ✅ Обнаружены четыре сценария |
| Playwright с аргументами файла `e2e` | ⚠️ Chromium не запустился |
| Дополнительный рендеринг React и проверка компонентов через jsdom с подменой API | ✅ |
| `git diff --check` | ✅ |

`make check-configurations` подтвердил контракты всех конфигураций — 235 для `none`, 491 для `crypto`, 311 для `trade`, 243 для `automotive`.

### Вызовы `filter.Resolve` и `BuildConditions` вне репозиториев списков

| Место | Поведение |
|---|---|
| `internal/infrastructure/reporting/compiler/compiler.go` · `applyAdvancedFilters` | Принимает составные поля и синтетический вид согласно п. 5. |
| `internal/infrastructure/reporting/compiler/compiler.go` · `applySimpleFilters` | Составные поля отклоняются на этапе `validateParameters`. |
| `internal/infrastructure/storage/postgres/filter/builder.go` · `BuildConditions` | Общий построитель SQL вызывает `filter.Resolve` по серверному описанию поля. |
| `internal/infrastructure/storage/postgres/filter/builder.go` · `buildRelatedCondition` | Принимает составные поля зарегистрированных частей. Путь обычной вложенной ссылки их запрещает. Для надстроек сохраняются ограничения 028. |
| `configurations/crypto/infrastructure/storage/postgres/portal_repo/portal_withdrawal_list.go` · `DashboardRepo.ListAdminWithdrawalRequestsPage` | Использует явный список обычных полей заявки на вывод. Составных полей в списке нет. |
| `pkg/sdk/filter/filter.go` · `Resolve` | Существующий фасад делегирует вызов `core.Resolve`. Собственного описания составных полей не создаёт. Публичный фасад не изменён. |

Других производственных вызовов `BuildConditions`, кроме базовых репозиториев справочников и документов, не обнаружено.

## Отступления

- **Критерий 16 частично проверен.** macOS отклоняет запуск Chromium с `MachPortRendezvousServer: Permission denied (1100)`. Автоматическая проверка разрешений отклонила повторные запросы на запуск вне песочницы без дополнительного объяснения. Четыре сценария обнаруживаются Playwright, но выполнение их браузерных шагов не подтверждено.
- В качестве дополнительной проверки запущены временные тесты React и jsdom вне репозитория. Подтверждены добавление фильтра, восстановление пары и подписи, смена вида, запоздалая загрузка метаданных, выбор объекта, переключение вариантов и формирование ссылки отчёта. Полный цикл сохранения представления в браузере остаётся непроверенным.
- `report-variants.ts`, `filter-config-dialog.tsx` и `useEntityListPage.ts` не потребовали отдельных изменений. Они используют общие схемы, метаданные и построитель отборов, расширенные в рамках задачи.
- Дополнительно изменён `frontend/lib/metadata-columns.ts`, поскольку существующий рендерер показывал одинаковый прочерк для пустой ссылки и недоступной цели.
- Для получения представлений отчёта расширен `internal/core/security/cel_projection.go`. Это позволяет включать в сокращённую SQL-проекцию поля, необходимые действующим CEL-политикам.
- Подключение авторизованного reader выполнено через общий `Compiler.WithReader` в HTTP-обработчике и генераторе отчётов. Реализация `PrincipalLoader` не изменялась.
- Проверка регистрации составного поля ограничена SQL-источником `base`, который использует существующий компилятор для прямой проекции полей набора. Дополнительно запрещена публикация физических колонок через обычные поля набора, даже если само логическое поле в набор не включено.

Конфигурации, миграции и файлы согласования не изменял. Предшествующие изменения рабочего дерева сохранены.

## Вопросы к архитекторам

Нет.