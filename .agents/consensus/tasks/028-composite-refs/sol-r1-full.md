## Сделано

- Пп. 1–2. В `internal/core/entity/typed_ref.go` реализованы значение, проверка и JSON. В `internal/metadata/{inspector,registry,typed_ref}.go`, `internal/configuration/configuration.go` и `internal/infrastructure/http/v1/{read_metadata,factory_registry,auto_extension,routes_catalogs,routes_documents}.go` добавлены проверка объявлений и разрешение ключей после сборки слоёв.
- Пп. 3–4. В `internal/infrastructure/storage/postgres` изменены `struct_utils.go`, `typed_rows.go`, `authorized_read.go`, `keyset_scan.go`, `catalog_repo/base.go`, `document_repo/{base,parts}.go`, `filter_fields.go` и `filter/builder.go`. Две физические колонки читаются как одно поле, фильтрация и сортировка по ним отклоняются.
- Пп. 5, 8. В `internal/domain/{typed_refs,service,document_service,header_document_service}.go`, `http/v1/auto_registration.go` и `postgres/{typed_guard,ref_finder_repo,ref_deleter_repo}.go` добавлены проверка каждого вхождения, общий порядок блокировок, поиск по паре, включая собственную таблицу, и защита удаления.
- П. 6. В `internal/domain/registers/accumulation/{schema,control,register}.go`, `internal/domain/posting/engine.go`, `internal/core/entity/{document,register}.go`, `postgres/register_repo/{accumulation,information}.go`, `postgres/migration/{accumulation,accumulation_ddl}.go`, `db/migrations/00005_accumulation_registers.sql` и `internal/application/readaccess/{movement_refs,movements}.go` реализованы составные измерения, контроль, сторно по сохранённому состоянию, сверка движений с записанным документом, режим drop_zero и проекция движений с учётом прав.
- П. 7. В `http/v1/{auto_dto,auto_registration}.go`, `postgres/reference_resolver.go`, `http/contracts/generator.go` реализованы значения и представления. Обновлены `frontend/types/generated/http-contracts.ts` и `frontend/lib/generated/http-contract-schemas.ts`.
- П. 9. В `http/v1/{auto_import,handlers/list_export}.go` и `reporting/compiler/discovery.go` исключены составные поля из импорта и отчётов, выгрузка берёт представление.
- П. 10. Изменены `frontend/components/shared/{auto-form,compound-reference-field,table-part-editor,document-movements-page}.tsx`, `app/(main)/admin/find-references/page.tsx`, `lib/{ref-resolver,form-layout,grid-paste,metadata-columns,schemas/entity-values,table-part-rows}.ts`, `types/common.ts`. Реализованы выбор типа и объекта, сохранение недоступной пары, кеш по типу и ID, отображение в списке и движениях.
- П. 11. Обновлены `pkg/sdk/{entity/entity,sdk,sdk_test}.go`, версия 5.11.0, `docs/sdk/CHANGELOG.md`, `docs/systems/{core-layer,posting-engine,marked-deletion,related-documents,data-import,reporting-system,filtering,extension-api}.md`, `db/migrations/README.md`. Конфигурации и два исключённых файла не менял. Коммитов нет.

Фикстура `newPairFixture` в `internal/infrastructure/http/v1/typed_ref_integration_test.go` следует образцам `handlers/document_presenter_integration_test.go` и `postgres/register_repo/accumulation_integration_test.go`. Для keyset использован `postgres/catalog_repo/keyset_integration_test.go`. На `testsupport.NewSecurityTenants` создаются PairCat и PairDoc, совмещающие роли источников и целей, часть Lines и регистр NonNegative через генератор DDL. Документ построен через AutoDocument.Build, запись и проведение выполняются через сервис. Для фронтенда использованы `subordinate-catalogs.spec.ts` и `form-draft.spec.ts`. В редакции 3 раздел «Решения» заканчивается п. 5, требования к фикстуре взяты из «Критериев приёмки».

## Критерии приёмки

Ниже `v1` означает `./internal/infrastructure/http/v1`, `pg` — `./internal/infrastructure/storage/postgres`. Матрица описывает проверки в коде. Итоговый запуск тестов с БД и Chromium заблокирован окружением.

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/core/entity` · `TestTypedRefJSON` | Сериализация и чтение пары, пустого значения и null, отказ неполной паре. |
| 2 | `./internal/metadata`, `./internal/configuration`, `v1` · `TestTypedRefDeclaration` | Шапка и встроенная строка, имена целей при обоих порядках регистрации. Отказ пустому и неизвестному списку, встраиванию, коллизии, длинному имени, ресурсу, регистру сведений и трём способам расширения. |
| 3 | `pg/catalog_repo`, `v1` · `TestTypedRefRoundTrip` | Две пары и соседние поля, две строки разных типов, GetByID, GetByCode, GetByIDForUpdate, ReadOne.Fields, keyset в обе стороны, NULL и CHECK, 400 для фильтра и сортировки. |
| 4 | `pg/catalog_repo`, `v1` · `TestTypedRefWriteValidation` | Недопустимый тип и путь ошибки, разные списки, собственная пара, помеченная и отсутствующая цель, BeforeCreate. Барьер pg_blocking_pids в обоих порядках для Delete, двух целей и помеченного источника. Проверяются результаты DeleteMarked и SQL на висячие ссылки. |
| 5 | `pg/register_repo`, `./internal/domain/registers/accumulation` · `TestTypedRefDimension` | DDL, расхождения типа и колонки, четыре комбинации двух типов и ID, одиночный, парный и типовой фильтры, чтение итогов и движений, разные ключи блокировки. |
| 6 | `./internal/domain/{posting,registers/accumulation}`, `v1` · `TestTypedRefRecorderRule`, `v1` · `TestTypedRefRecorderRuleStored` | Сохранённые Posted и версия против поддельных, документ без полей для остатков и оборотов, PostAndSave на себя, смена цели, отказ сторонней паре, Unpost, незаписанная правка строки хуком, откат записи, пометка и совместное удаление с подсчётом движений и итогов. Покрытие частичное. |
| 7 | `v1` · `TestTypedRefShortageMessage` | Расход без остатка с BindNames и без него, код INSUFFICIENT_BALANCE, номер с «от» либо нейтральная подпись, отсутствие ID цели в сериализованной ошибке. |
| 8 | `./internal/application/readaccess`, `v1` · `TestTypedRefMovementsView`, `v1` · `TestTypedRefReferences`, `TestTypedRefReferencesSameTable`, `TestTypedRefOverHTTP` | Пара и имя в движении, отсутствие resolver и недоступная цель, отдельные запреты MovementSources и PolicyField, скрытие связей при сохранении запрета удаления, 403 при PUT. |
| 9 | `v1` · `TestTypedRefOverHTTP`, `./internal/infrastructure/http/contracts` · `TestTypedRefContract` | POST, повтор, GET, список, PUT с шапкой и строкой, сравнение с обычной ссылкой без права чтения, очистка пропущенных полей и скаляра, nullable TypeScript и Zod. POST с id возвращает 400. |
| 10 | `v1` · `TestTypedRefReferences`, `TestTypedRefReferencesSameTable` | Шапка, часть, собственная и взаимная ссылки, одинаковый ID другого типа, тип вне списка, отдельное и совместное удаление, GET related-documents с доступом и без него. |
| 11 | `./internal/infrastructure/reporting/compiler`, `v1`, `v1/handlers` · `TestTypedRefUnsupportedSurfaces`, `pg/catalog_repo` · `TestTypedRefRoundTrip` | Открытый и вложенный пути в отчёте, отказ явному сопоставлению, сохранение значения при matchByCode, представление в экспорте и 400 на фильтре. |
| 12 | `pg/register_repo` · `TestTypedRefDimension/TestZeroBalancesAreRemoved`, `pg/migration` · `TestZeroBalancesAreRemoved` | Два ресурса, частичный и полный ноль, компенсация и отмена, сравнение текущих итогов с BalancesAt и Turnovers, расхождение триггера, цикл версий 5 → 4 → 5. Регрессия обычного регистра проверяется существующими тестами. |
| 13 | `frontend/tests/typed-ref-field.spec.ts`, `frontend/tests/unit/typed-ref.spec.ts` | Браузерный сценарий шапки с недоступной целью, единственным типом, выбором, сменой типа и очисткой. Unit проверяет одинаковый UUID, кеш, черновик, строку, режим чтения, ключ списка и отказ вставке. Частично. |
| 14 | `./internal/architecture/...`, `./pkg/sdk` · `TestCompatible` | Ограничения фасада и совместимость версий 5.11 и 5.12. |
| 15 | Пакеты из `integration`, включая `pg/register_repo` · `TestDeclarativeRegisterKeepsBalances`, `TestDeclarativeRegisterCheckFindsDrift`, `TestNonNegativeRegister*`, `./configurations/trade/content` · `TestMoneyAccountsDeletionPlan` | Полный прогон платформы и trade не завершён. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — код 0. При сборке предупреждение `go: writing stat cache: open … operation not permitted`. Обе команды vet без вывода.
- `go test -short ./internal/architecture/...` — `ok github.com/alex-bogatiuk/metapus/internal/architecture 0.818s`.
- `go test -short ./internal/... ./pkg/... ./cmd/http-contracts/...` — `ok github.com/alex-bogatiuk/metapus/cmd/http-contracts (cached)`.
- `golangci-lint run ./...` — `0 issues.`
- `go run ./cmd/http-contracts -check` и `make check-configurations` — код 0 у обеих команд. Последние строки `Verified 311 registered HTTP contracts and schemas of trade`, `Verified 243 registered HTTP contracts and schemas of automotive`. Для make использована отдельная копия дерева, чтобы Next не переписал frontend/next-env.d.ts.
- В `frontend/` команда `npx tsc --noEmit` завершилась с кодом 0 без вывода. `npm run test:unit` — `257 passed (1.9s)`.
- В `frontend/` команда `WATCHPACK_POLLING=true E2E_FRONTEND_PORT=3198 npx playwright test tests/typed-ref-field.spec.ts --reporter=line` — `bootstrap_check_in … Permission denied (1100)`, `1 failed`. Chromium не запустился.
- `METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable go run ./cmd/integration-test -v $(cat .agents/consensus/tasks/028-composite-refs/integration)` — `test PostgreSQL cluster is unavailable`, `exit status 1`. Ранее до обрыва прошли отдельные прогоны v1 и migration, в журнале неполного запуска есть PASS для TestTypedRefDimension, TestDeclarativeRegisterKeepsBalances, TestDeclarativeRegisterCheckFindsDrift и трёх TestNonNegativeRegister. Это не подтверждает финальную редакцию.
- `go test -tags integration -run '^$' ./internal/infrastructure/http/v1 ./internal/infrastructure/storage/postgres/register_repo ./internal/infrastructure/storage/postgres/catalog_repo` — код 0, `[no tests to run]`. Проверена только компиляция. `git diff --check -- internal frontend pkg docs db` — без вывода.

## Отступления

- Критерии 4 и 10. BaseDocumentRepo.Delete ставит пометку. Физическое удаление документа проверяется через DeleteMarked. Отдельного теста физического DELETE через BaseDocumentService.Delete нет. Автоматическое подключение проверки обеспечивают AutoCatalog и AutoDocument. При ручной сборке BaseDocumentService требуется передать TypedRefs.
- Критерий 6. Полный сценарий с PostgreSQL написан для BaseHeaderDocumentService. Нет отдельного интеграционного сценария поддельного состояния через второй сервис и полной SQL-сверки A и B после каждого перепроведения. Для документа без составных полей и оборотного регистра есть unit-тесты.
- Критерий 9. Строгий DTO создания отклоняет неизвестное поле id. Сохранил требование п. 6 и действующее поведение. Тест ждёт 400, затем проверяет создание без id и серверный ID. Это расходится с ожидаемым 201 на первый запрос.
- Критерии 3, 10 и 11. Часть проверок выполнена через общую HTTP-фикстуру. Импорт проверен через функции подбора и сопоставления колонок, экспорт через функцию подготовки строки. Полного HTTP-сценария предпросмотра и выгрузки нет.
- Критерий 13. Unit-тесты используют штатный Playwright Test вместо отсутствующего Vitest. Нет браузерной проверки выбора в строке и отображения движений. Список и режим чтения проверены на уровне функций.
- Критерии с БД и 15. Порт 55432 закрыт, Docker Desktop остановлен. Временный PostgreSQL не смог выполнить shmget. Автоматическая проверка отклонила запуск Docker Desktop с metapus-it-pg, временного PostgreSQL и Chromium вне песочницы с сообщением `approval request failed` без дальнейшего объяснения.

## Вопросы к архитекторам

- Для критерия 9 следует ли отдельно разрешить игнорирование входного id в строгом DTO создания документа?

