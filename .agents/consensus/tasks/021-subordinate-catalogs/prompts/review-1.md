# Задача 021, ревью, цикл 1

Проверь реализацию среза 021 «Подчинённые справочники (владелец)» по согласованной спецификации.

Материалы:
- спецификация: `.agents/consensus/tasks/021-subordinate-catalogs/spec.md`; решения трёх раундов проектирования — `design-discussion.md`; твои замечания — `astra-design-1..3.json`;
- полный diff от HEAD, включая новые файлы: `.agents/consensus/tasks/021-subordinate-catalogs/diff-r1.patch`;
- отчёт исполнителя `sol-r1.md` — материал для проверки, а не истина. В нём есть отступление: снятие пометки может ждать незафиксированную вставку того же кода у соседа вне ветви. Оцени это отступление;
- строки Go без покрытия: `coverage-r1.txt`; gates зелёные, включая интеграционные `TestSubordinateCatalog.*` и e2e `tests/subordinate-catalogs.spec.ts`: `gates-r1.log`, `integration-r1.log`.

Читай изменённые функции целиком в рабочем дереве. Проверь:
1. Каждый критерий приёмки. Тест должен доказывать утверждение во всех названных состояниях и детерминированно. Открой `cmd/scaffold/subordinate_integration_test.go`, `subordinate_concurrency_integration_test.go`, `internal/infrastructure/http/v1/catalog_ownership_test.go`, `pkg/sdk/registry/ownership_test.go`, `frontend/tests/subordinate-catalogs.spec.ts`. Проверь, не подогнан ли тест под поведение и действительно ли барьеры создают заявленный порядок.
2. Протокол каскада (`internal/domain/owned_catalogs.go`, `http/v1/catalog_ownership.go`, `catalog_repo/owned.go`): захват «всё или ничего», повтор от корня, бюджет, проверка ветви после хуков, авторизация каждого перехода, READ COMMITTED.
3. Запись (`service.go`): порядок блокировок справочников и `FOR SHARE` владельца, проверки по заблокированной версии, код в области владельца, 23505 → 409.
4. Взаимодействие с другими механизмами платформы, которые оборачивают или заменяют сервис и репозиторий справочника: расширения (`catalog_repo/extension.go`, `auto_extension.go`), явные регистрации с собственными DTO и сервисами, FLS списка и фильтров, удаление помеченных, «Найти ссылки».
5. Загрузка (`auto_import.go`, `import_owner.go`): разрешение владельца, однозначность после всех проверок чтения, `matchByCode` по паре.
6. Фронтенд: секции, ключ вкладки и черновика с `ownerId`, удалённая синхронизация в `site-header.tsx`, колонка и отбор, `playwright.config.ts` и установка тестовых контрактов.
7. Документация и SDK 5.6.0.

Замечания Lead (без тебя) — `review-r1-lead.md`; не читай его до своего вывода.

Отвечай по схеме `review-verdict.json`. Нумеруй замечания с A24 (A1–A23 заняты проектированием). У каждого замечания укажи файл, строку, тяжесть и причину (`spec_gap`, `executor_error`, `design_change`, `pre_existing`, `tooling_gap`).
