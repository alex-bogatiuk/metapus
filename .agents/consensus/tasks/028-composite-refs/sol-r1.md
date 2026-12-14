## Сделано

Реализованы изменения по пунктам 1–11 спецификации, добавлены тесты и обновлена документация. Коммитов и смены ветки нет. Исключённые файлы не изменял.

**Полный отчёт с перечнем файлов и результатами проверок** — [sol-r1.md](/private/tmp/sol-r1.md).

Сохранить его в `.agents/consensus/tasks/028-composite-refs/sol-r1.md` не удалось. Каталог доступен только для чтения, автоматическая проверка отклонила запрос записи с сообщением `approval request failed`.

## Критерии приёмки

В таблице `pg` означает `./internal/infrastructure/storage/postgres`, `v1` — `./internal/infrastructure/http/v1`.

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/core/entity` · `TestTypedRefJSON` | Пара, null, отказ неполному значению |
| 2 | `./internal/metadata`, `./internal/configuration`, `v1` · `TestTypedRefDeclaration` | Объявления, порядок регистрации, ошибки метаданных |
| 3 | `pg/catalog_repo`, `v1` · `TestTypedRefRoundTrip` | Две ссылки, строки, чтение, проекции, keyset, CHECK |
| 4 | `pg/catalog_repo`, `v1` · `TestTypedRefWriteValidation` | Валидация, хуки, гонки записи и удаления в обоих порядках |
| 5 | `pg/register_repo`, `./internal/domain/registers/accumulation` · `TestTypedRefDimension` | DDL, расхождения схемы, парные фильтры, ключи блокировки |
| 6 | `./internal/domain/posting`, `./internal/domain/registers/accumulation`, `v1` · `TestTypedRefRecorderRule`, `TestTypedRefRecorderRuleStored` | Состояние из БД, допустимые движения, откат, отмена и удаление. Частично |
| 7 | `v1` · `TestTypedRefShortageMessage` | Представление дефицита с именем и без него, отсутствие UUID |
| 8 | `./internal/application/readaccess`, `v1` · `TestTypedRefMovementsView`, `TestTypedRefReferences`, `TestTypedRefOverHTTP` | Права на движения, скрытие связей, запрет записи |
| 9 | `v1` · `TestTypedRefOverHTTP`, `./internal/infrastructure/http/contracts` · `TestTypedRefContract` | POST, PUT, повтор, чтение, очистка и контракты. Есть расхождение по входному ID |
| 10 | `v1` · `TestTypedRefReferences`, `TestTypedRefReferencesSameTable` | Своя таблица, взаимные ссылки, удаление и связанные документы |
| 11 | `./internal/infrastructure/reporting/compiler`, `v1`, `v1/handlers` · `TestTypedRefUnsupportedSurfaces` | Отчёты, импорт, сохранение при matchByCode и выгрузка |
| 12 | `pg/register_repo` · `TestTypedRefDimension/TestZeroBalancesAreRemoved`, `pg/migration` · `TestZeroBalancesAreRemoved` | Частичный и полный ноль, компенсация, сверка итогов, миграции |
| 13 | `frontend/tests/typed-ref-field.spec.ts`, `frontend/tests/unit/typed-ref.spec.ts` | Выбор, очистка, кеш, черновик, строка и вставка. Частично |
| 14 | `./internal/architecture/...`, `./pkg/sdk` · `TestCompatible` | Архитектурные ограничения, SDK 5.11.0 |
| 15 | Пакеты из `integration` | Полный регрессионный прогон заблокирован |

Основная фикстура `newPairFixture` построена на `testsupport.NewSecurityTenants` по образцам `document_presenter_integration_test.go` и `accumulation_integration_test.go`.

## Проверки

| Команда | Результат |
|---|---|
| `go build ./...` | ✅ Код 0, предупреждение о записи кеша |
| `go vet ./...` | ✅ |
| `go vet -tags integration ./...` | ✅ |
| `go test -short ./internal/architecture/...` | ✅ |
| `go test -short ./internal/... ./pkg/... ./cmd/http-contracts/...` | ✅ |
| `golangci-lint run ./...` | ✅ `0 issues.` |
| `go run ./cmd/http-contracts -check` | ✅ Все четыре конфигурации |
| `make check-configurations` | ✅ Все четыре конфигурации |
| `npx tsc --noEmit` | ✅ |
| `npm run test:unit` | ✅ `257 passed (1.9s)` |
| Интеграционные тесты из `integration` | ❌ `test PostgreSQL cluster is unavailable` |
| Playwright критерия 13 | ❌ `bootstrap_check_in … Permission denied (1100)` |
| `git diff --check` | ✅ |

Интеграционные пакеты с последними изменениями компилируются. До прерывания прошли отдельные интеграционные проверки регистров, гонок и миграций. Полный итоговый прогон не подтверждён.

## Отступления

- **Критерии 4 и 10.** `BaseDocumentRepo.Delete` фактически устанавливает пометку удаления. Физическое удаление документа проверяется через `DeleteMarked`.
- **Критерий 6.** Нет полного интеграционного сценария поддельного состояния через второй сервис и SQL-сверки обеих целей после каждого перепроведения.
- **Критерий 9.** Строгий DTO отклоняет входной `id` с HTTP 400. Сохранил действующее поведение согласно п. 6. Критерий требует HTTP 201.
- **Критерий 11.** Предпросмотр импорта и выгрузка проверены на уровне функций.
- **Критерий 13.** Использован штатный Playwright Test вместо отсутствующего Vitest. Браузерное покрытие строки и движений неполное.
- **Окружение.** PostgreSQL на `55432` недоступен. Docker Desktop остановлен. Песочница запретила запуск временного PostgreSQL и Chromium. Автоматическая проверка отклонила запросы запуска вне песочницы с сообщением `approval request failed`.
- **Отчёт.** Сохранён в `/private/tmp/sol-r1.md` из-за ограничения записи в `.agents/`.

## Вопросы к архитекторам

- Следует ли для критерия 9 разрешить игнорирование входного `id` в строгом DTO создания документа?

**Готовность к приёмке частичная.** Сборка и статические проверки проходят. Остаются неподтверждённые интеграционные и браузерные сценарии.