## Сделано

- Добавил состояние функциональных опций на сессию, последовательное переключение через существующий step-up и повторное чтение при 422. Настройки доступны по `/settings?section=functional-options`. Файлы `frontend/stores/useOptionsStore.ts`, `frontend/app/(main)/settings/page.tsx` и `frontend/components/settings/functional-options-section.tsx`.
- Подключил правила доступности к боковому меню, палитре, спискам, маршрутам создания, командам ввода на основании и импорту. Код находится в платформенных `frontend/lib`, `frontend/components` и маршрутах `frontend/app/(main)`. Существующие карточки открываются по ID, введённый черновик восстанавливается после включения опции.
- Глобальный поиск читает действующие опции один раз при наличии привязанных сущностей. Сервис опций общий для поиска и `/options`. Код в `internal/domain/options`, `internal/infrastructure/search` и `internal/infrastructure/http/v1`.
- Обновил документацию слоёв конфигурации, настроек, палитры, импорта, связанных документов и архитектуры «Автобизнеса».

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `frontend/tests/unit/option-access.spec.ts` · `only free and enabled entities expose navigation and creation entry points`, `navigation and basis targets require the option and permission independently` | Все шесть состояний, включая загрузку метаданных и отсутствующий ключ в успешном ответе. Список, команда создания, копия и ввод на основании скрываются до подтверждения. Карточка по ID, другая сущность и настройки остаются. Все четыре сочетания права и опции проверены для навигации и цели ввода на основании. |
| 2 | `frontend/tests/unit/options-store.spec.ts` · `a single PUT is pending and replaces the full list and index from the response`, `a failed PUT keeps the list and 422 reconciles it with a new GET while locked`, `fetch retries after error and an empty response is loaded`, `responses from tenant A leave tenant B's list and pending PUT intact` | Ответ PUT заменяет список и индекс. Второе изменение отклоняется без запроса. При 500 список сохраняется, при 422 перечитывается под блокировкой переключения. Повтор после ошибки принимает пустой список. Поздний ответ A сохраняет список и ожидающий PUT тенанта B. |
| 3 | `./internal/infrastructure/search` · `TestSearchSkipsDisabledOptions` | Настоящий `readaccess.Service` с регистрирующим репозиторием. Один вызов порта опций при наличии привязки, проверки прав и чтение только для свободной и включённой сущностей. Ошибка опций останавливает поиск до прав и строк. Без привязок порт не вызывается. |
| 4 | `./cmd/scaffold` · `TestFunctionalOptionHidesSearch` | С PostgreSQL и метаданными реальной регистрации объект создаётся при включённой опции. После выключения поиск теряет конкретный ID, после включения возвращает его. Превью возвращает ту же карточку в обоих состояниях, пользователю без права чтения — 403. Поиск и `/options` используют один сервис. |
| 5 | `frontend/tests/functional-options.spec.ts` · `navigation waits for … when the other response has arrived` (оба порядка), `disabled navigation, list commands and all creation URLs leave records readable and new tabs clean`, `non-admin sees the creation block without the settings link`, `failed options load shows retry and recovers the form in the same page` | Меню и статические команды палитры ожидают подтверждения в обоих порядках. Выключение скрывает недавнюю копию и оставляет карточку. Строка списка доступна, панель, контекстное меню, Insert и F9 не открывают создание и копирование. Универсальная и собственная формы, копия и основание блокируются до записи черновика и запросов. Администратор видит ссылку, обычный пользователь — плашку. После 500 повтор открывает форму без перезагрузки. |
| 6 | `frontend/tests/functional-options.spec.ts` · `settings toggle refreshes an open section, enforces dependencies and preserves a hidden draft`, `settings report 422 and replace the dependency state from a fresh read`, `step-up cancellation leaves settings unchanged and confirmation applies the retry response`, `settings hide the section for an empty answer and show retry for an error` | Прямой адрес перекрывает выбранный раздел, пункт есть на широком и узком экранах. Проверены тело PUT, блокировка всех переключателей, индикатор, прямые зависимости в обе стороны и обновление раскрытой навигации. При включении обе формы доступны. При выключении поле черновика скрывается, повторное включение восстанавливает его. При 422 есть тост и GET, отмена step-up сохраняет значение, подтверждение применяет ответ. Ошибка GET даёт «Повторить», пустой ответ убирает раздел. |
| 7 | `frontend/tests/functional-options.spec.ts` · `form, related tree and related list offer only allowed basis targets from full source metadata`<br>`./cmd/scaffold` · `TestFunctionalOptionGatesCreation` | В форме, узле и строке связей из полных метаданных предлагается разрешённая цель рядом со скрытой выключенной. Команда из существующего документа выключенной опции открывает редактируемую форму цели с нужными `basisType` и `basisId`. Интеграция проверяет заполнение полей цели и её `basisId` по реальному документу выключенной опции. |
| 8 | `frontend/tests/functional-options.spec.ts` · `disabled-option import fixes matchByCode and reports the rejected new row` | Видно пояснение, флажок включён и заблокирован. Предпросмотр открывается, проверка и загрузка отправляют `matchByCode: true`. Ошибка строки 3 `OPTION_DISABLED` показывает номер и итог «Файл не загружен». |
| 9 | `frontend/tests/unit/configuration-boundary.spec.ts` · `platform UI does not import the configuration`, `platform UI does not use the configuration's vocabulary`, `app/ reaches the configuration only through route wrappers`<br>`./internal/architecture/...` | Проверены импорты платформы и границы сборки конфигураций на фронтенде и в Go. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/... ./internal/infrastructure/search/... ./internal/domain/options/... ./internal/infrastructure/http/v1/...` — прошёл.
- `golangci-lint run ./internal/... ./cmd/scaffold/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — контракты всех четырёх сборок совпали.
- `make check-configurations` — собраны none, crypto, trade и automotive.
- `cd frontend && npm run test:unit && npx tsc --noEmit && npm run lint` — 249 тестов, TypeScript и ESLint прошли.
- `E2E_FRONTEND_PORT=3199 npx playwright test tests/functional-options.spec.ts` — 11 сценариев прошли в контейнере Chromium, запуск с `--workers=2`.
- `go run ./cmd/integration-test -run '^TestFunctionalOption.*$' ./cmd/scaffold/` — три теста прошли на одноразовом PostgreSQL 17.
- `go test -tags integration -run '^TestAuthorizedSupplementalReadMatrixAcrossTenants$' ./internal/infrastructure/search` — прошёл на том же кластере.
- Два браузерных теста существующей валидации и создания контрагентов прошли. Проверка с инверсией фильтра поиска в Go overlay дала ожидаемое падение `TestSearchSkipsDisabledOptions`.
- `git diff --check` — прошёл.

## Отступления

- Полные метаданные связей читаются через `api.meta.getEntity`. Указанный в спецификации `useMetadataStore.getEntity` возвращает сводку из `/meta/entities` без `createBasedOn`. Маршрут передаёт ключ источника, компонент запрашивает полные метаданные по одному разу на тип через существующий сессионный кеш.
- Сборка `crypto` не объявляет маршруты заполнения на основании. В критерии 7 браузерный тест доказывает выбор цели, открытие формы и параметры ссылки. Заполнение из источника проверено отдельно на PostgreSQL.
- Локальный Chromium на macOS завершился до исполнения тестов из-за запрета регистрации Mach-порта. Тот же набор сценариев выполнен в контейнере Playwright v1.60.0 с Chromium и локальным приложением `crypto`.
- Политика файловой системы отклонила запись в `.agents/consensus/tasks/020-options-frontend/sol-r1.md`. Отчёт сохранён в рабочем каталоге.

## Вопросы к архитекторам

- Нет.
