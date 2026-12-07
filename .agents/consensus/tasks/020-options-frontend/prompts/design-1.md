# Задача 020, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/020-options-frontend/spec.md`. Срез — интерфейсная половина функциональных опций: раздел настроек с переключателями, скрытие точек входа (навигация, палитра команд, «Создать», копирование, «Создать на основании», форма `/new`) у сущностей выключенной опции и фильтр глобального поиска на сервере. Серверный механизм опций сделан в срезе 019 (коммит fd08e367): прочитай его спецификацию `.agents/consensus/tasks/019-functional-options/spec.md` и раздел «Функциональные опции» в `docs/systems/configuration-layers.md`.

Контекст. Стадия MVP: клиентов нет, совместимость не держим. `main` после коммита 378999d6. В поставляемых конфигурациях опций пока нет: проверка — на подменённом API в браузерном сценарии и на объявленных моделях `cmd/scaffold`.

Прочитай:
- план: `docs/automotive/architecture.md` (§2 таблица опций и «Три правила для опций», §6, §7 этап 1);
- сервер 019: `internal/domain/options/`, `internal/infrastructure/http/v1/options.go`, `routes_system.go` (`RegisterOptionsRoutes`), `router.go` (поиск ~255), `internal/infrastructure/search/service.go`, `cmd/scaffold/options_integration_test.go`;
- фронт: `frontend/lib/navigation-access.ts`, `frontend/lib/command-nav-items.ts`, `frontend/components/layout/app-sidebar.tsx`, `frontend/components/layout/command-palette.tsx`, `frontend/components/shared/auto-list.tsx`, `catalog-list-page.tsx`, `auto-form.tsx` (~1000, `createBasedOn`), `related-documents-page.tsx`, `frontend/stores/useMetadataStore.ts`, `frontend/lib/auth-scope.ts`, `frontend/app/(main)/settings/page.tsx`, `frontend/lib/settings-registry.ts`, `frontend/lib/api/core.ts` (step-up), сгенерированные `frontend/lib/generated/http-contract-routes.ts` и `frontend/types/generated/http-contracts.ts` (`OptionResponse`, `EntitySummaryResponse.option`, `CreateBasedOnDef.option`);
- тесты фронта: `frontend/tests/unit/navigation-access.spec.ts`, `frontend/tests/unit/configuration-boundary.spec.ts`, `frontend/tests/helpers.ts`, пример браузерного сценария с подменой API `frontend/tests/exchange-rates.spec.ts`, `frontend/playwright.config.ts`, `frontend/playwright.unit.config.ts`;
- правила: `.agents/rules/GLOBAL.md` (стиль фронтенда), скилл `metapus-architecture` (`.agents/skills/metapus-architecture/SKILL.md`).

Оцени:
1. **Домен и UX.** Что скрывать при выключенной опции: навигацию целиком (как командный интерфейс 1С) или только создание; список по прямой ссылке; форма `/new`; «Создать на основании»; глобальный поиск. Как это делают 1С (функциональные опции в командном интерфейсе и полнотекстовом поиске), Odoo (группы `group_*` из `res.config.settings` скрывают меню и поля), SAP Fiori (launchpad по business catalogs). Раздел настроек: группировка по слою, блокировки переключателей по прямым соседям, без оптимистичного переключения, step-up.
2. **Механизм фронта.** Отдельное хранилище с областью сессии, правило «скрыто до загрузки», сопоставление пунктов по URL как у прав, места фильтрации — всё ли покрыто (вкладки, избранное, недавние, дашборд, горячие клавиши «создать»), не упущены ли пути к `/new`.
3. **Сервер.** Фильтр поиска в `search.Service`, порт чтения опций, общий `options.Service` у роутера, превью по ID без фильтра, ошибка чтения опций.
4. **Сквозные механизмы.** Полнота таблицы: черновики форм, загрузка из файла, связанные документы, помеченные объекты, многоарендность.
5. **Критерии и тесты.** Докажут ли они утверждения; реалистичен ли браузерный сценарий в конфигурации `crypto` с подменой `/meta/entities` и `/options`; чего не хватает.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй A1, A2, ….
