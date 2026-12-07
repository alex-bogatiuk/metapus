# Задача 020, ревью, цикл 1

Проверь реализацию среза 020 «Функциональные опции в интерфейсе» по согласованной спецификации.

Материалы:
- спецификация: `.agents/consensus/tasks/020-options-frontend/spec.md`; решения раунда 1 — `design-discussion.md`; твои замечания проектирования — `astra-design-1.json`;
- полный diff от HEAD, включая новые файлы: `.agents/consensus/tasks/020-options-frontend/diff-r1.patch`;
- отчёт исполнителя: `sol-r1.md` (кратко) и `sol-r1-full.md` (подробно) — материал для проверки, а не истина;
- строки Go без покрытия: `coverage-r1.txt`; gates зелёные, включая e2e `tests/functional-options.spec.ts`: `gates-r1.log`.

Читай изменённые функции целиком в рабочем дереве. Проверь:
1. Каждый критерий приёмки: тест доказывает утверждение во всех названных состояниях, детерминированно. Открой `frontend/tests/unit/option-access.spec.ts`, `options-store.spec.ts`, `frontend/tests/functional-options.spec.ts`, `internal/infrastructure/search/service_test.go`, `cmd/scaffold/options_integration_test.go`, а также правки существующих тестов (`tests/integrations.spec.ts`, `tests/helpers.ts`) — не подогнан ли тест под поведение.
2. Правило доступности (`frontend/lib/option-access.ts`, `navigation-access.ts`) и его применение: боковое меню и мобильный режим, палитра и недавние, список (`catalog-list-page.tsx`, `auto-list.tsx`), маршруты создания и `OptionCreateGate`, `AutoForm`, связанные документы, диалог загрузки. Отдельно — пункты навигации и маршруты, у которых нет сущности в метаданных, в каждой конфигурации (`frontend/configuration/*/lib/navigation.ts`): не исчезают ли они.
3. Хранилище `useOptionsStore`: одно переключение, поколение сессии, 422, повтор после ошибки; раздел настроек и `?section=`.
4. Сервер: `search.Service`, `options.Service.EnabledKeys`, сборка в `router.go`.
5. Документация.

Замечания Lead (без тебя) — `review-r1-lead.md`; не читай его до своего вывода.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй A1, A2, …; у каждого — файл, строка, тяжесть и причина (`spec_gap`, `executor_error`, `design_change`, `pre_existing`, `tooling_gap`).
