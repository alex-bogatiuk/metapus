# Command Palette (Ctrl+K)

> **TL;DR:** Глобальная точка входа для навигации, открытия страниц по ссылке, поиска по данным, контекстных действий, калькулятора и **предпросмотра сущностей**. Вызывается через `Ctrl+K`, `Ctrl+L` или кнопку «Поиск» в хедере. Объединяет в себе `FavoritesPopover`, `RecentPopover`, глобальный поиск по бизнес-данным и preview panel.

> **Тип:** Concept
> **Аудитория:** Frontend Developer, AI-Agent
> **Связанные:** [reference/keyboard-shortcuts.md](../reference/keyboard-shortcuts.md), [systems/dashboard-widgets.md](dashboard-widgets.md)

---

## 1. Архитектура

Command Palette — клиентская система, построенная на shadcn/ui `<Command>` (cmdk) + `<Dialog>`.
Монтируется один раз в `AppShell`, доступна из любого экрана.

```
AppShell
  └── CommandPalette
        ├── useCommandPaletteStore   (Zustand: isOpen, contextActions)
        ├── useFavoritesStore        (закладки пользователя на страницы)
        ├── useRecentStore           (недавно открытые страницы)
        ├── useOptionsStore          (действующие функциональные опции)
        ├── useMetadataStore         (метаданные сущностей для группировки результатов)
        ├── command-intent.ts        (взаимоисключающие режимы и проверка внутренних URL)
        ├── navigation.ts            (реестр навигации: меню и пункты палитры)
        ├── command-nav-items.ts     (статический + динамический индекс навигации)
        ├── calc-engine.ts           (встроенный калькулятор)
        ├── api.search.query()       (клиент глобального поиска по данным)
        ├── api.search.preview()     (клиент предпросмотра сущности)
        └── EntityPreviewCard        (универсальная карточка предпросмотра)
```

## 2. Режимы работы

### Zero-state (пустой запрос)

При открытии палитры без ввода отображаются секции (в порядке приоритета):

| Секция | Источник данных | Лимит |
|--------|----------------|-------|
| ⚡ **Действия** | `useCommandPaletteStore.contextActions` | все |
| ⭐ **Избранное** | `useFavoritesStore.items` | 7, при вводе все подходящие |
| 🕒 **Недавнее** | `useRecentStore.items` | 7 |

Ссылки на списки в «Избранном» и «Недавнем» учитывают права и доступность опции, включая копирование и ввод на основании с параметрами в URL. Права зарегистрированных команд сопоставляются с точным путём ссылки без строки запроса и конечного слеша. Карточки по ID остаются доступны.

В Избранное попадает любая страница: список, карточка, отчёт, обработка, раздел администрирования. Команда «Добавить в избранное» есть в контекстном меню вкладки (для любой вкладки), выполняется двойным кликом по открытой вкладке и стоит последней строкой группы «Избранное» в палитре (для активной). Общая логика находится в `hooks/useFavorite.ts`. Команда недоступна для главной страницы, незаписанного объекта (`/new`) и пока настройки пользователя не загружены, потому что сохранение заменяет список целиком. Если закладок нет, группа стоит после «Недавнего», а без них — в конце списка: `Ctrl+K` и `Enter` открывают страницу, а не меняют избранное.

Вкладку страницы из избранного отмечает жёлтая полоска у иконки. Подсказка, меню и доступное имя вкладки повторяют это словами.

Ключ закладки — путь страницы без строки запроса, как у вкладки. Фильтры списка и параметры отчёта в закладку не входят. Название берётся из заголовка вкладки и обновляется при открытии страницы, когда заголовок уточнён. Иконка определяется по адресу. Предпросмотр по `→` есть только у карточек справочников и документов.

На элементах Избранного при выделении появляется кнопка `StarOff` — снятие из избранного прямо в палитре.

В «Недавнее» попадает страница, показанная на экране, каким бы путём её ни открыли: запись ведёт только `hooks/useRecordVisit.ts`. Одна страница занимает одну строку, ключ — путь. Адрес хранится вместе с параметрами, поэтому список открывается с прежними фильтрами. Карточка появляется, когда известно её название. Главная и незаписанные объекты (`/new`) не попадают. Хранится 20 страниц в `localStorage`, при новом входе список начинается заново.

Те же списки открываются из бокового меню пунктами «Недавнее» и «Избранное» ([меню](extension-api.md)). Закреплённые закладки (`pinned`) стоят в начале списка и в меню, и в палитре. Если сервер не сохранил изменение, избранное возвращается к сохранённому виду и появляется сообщение об ошибке.

Без запроса видны первые 7 закладок: сначала закреплённые, затем последние добавленные. При вводе поиск идёт по названиям всех закладок: каждое набранное слово должно входить в название. Команда добавления находится по началу своих слов, от трёх букв, чтобы не попадать в поиск страниц.

### Search-state (ввод текста)

Поиск по навигационному индексу. Каждое набранное слово должно входить в название или ключевые слова (`commandFilter` в `lib/command-filter.ts`), «ё» и «е» не различаются. Нечёткое совпадение по отдельным буквам не показывается: из-за него имя контрагента приводило к случайному разделу.

От 3 символов тот же текст ищется и в данных (`GET /api/v1/search`, debounce 300 мс). Найденные записи стоят группами по типу после страниц, поэтому ответ сервера не меняет выделенную строку под `Enter`. Ответ на прежний текст отбрасывается. Выражения и ссылки на сервер не отправляются.

Страницы группируются по секциям:

| Секция | Ключ | Пример элементов |
|--------|------|------------------|
| **Перейти** | `navigate` | Контрагенты, Мерчанты, Кошельки |
| **Создать** | `create` | Действия создания сущностей с capability create |
| **Отчёты** | `report` | Журнал документов |
| **Система** | `system` | Настройки системы, Журнал событий, Горячие клавиши |

Индекс строится из двух источников:
1. **Статический** — пункты с русскими ключевыми словами из реестра навигации (`lib/navigation.ts`): платформенные и добавленные конфигурацией через `registerNavigation({ commands })`; пункт с `permission` виден только при этом праве
2. **Динамический** — сущности из `useMetadataStore`, не покрытые статическим списком

Статические и динамические пункты списка и команды создания видны при достаточном праве и подтверждённой доступности сущности. Проверка опции учитывает путь ссылки без строки запроса.

### URL-state (внутренняя ссылка)

Путь, начинающийся с `/`, или абсолютный URL текущего домена активирует режим открытия страницы. Палитра скрывает остальные группы и показывает одну команду «Открыть страницу». Переход выполняется только после `Enter` или клика.

| Ввод | Результат |
|------|-----------|
| `/documents/crypto-invoice/…` | Открыть внутреннюю страницу |
| `https://<текущий-домен>/catalogs/…` | Нормализовать до внутреннего пути и открыть страницу |
| `https://example.com/…` | Показать ограничение: ссылка ведёт за пределы Metapus |
| `javascript:…` или некорректный URL | Показать ошибку распознавания |

Query-параметры и hash сохраняются в адресе перехода. Идентификатор вкладки строится только из `pathname`, поэтому разные состояния одной страницы не создают дубликаты вкладок.

`Ctrl+L` открывает эту же палитру с текущим внутренним URL, выделенным целиком. Это сохраняет быстрый сценарий вставки ссылки без отдельного элемента в хедере.

### Calc-state (математическое выражение)

Если ввод содержит цифры и оператор (`+−*/^%`), активируется встроенный калькулятор.
Парсер: recursive descent (без `eval`/`Function` — полная безопасность).

| Ввод | Результат |
|------|-----------|
| `150 * 1.2` | `180` |
| `200000 * 15%` | `30 000` |
| `2 + 3 * 4` | `14` (приоритет операций) |
| `(100 + 50) * 2` | `300` |
| `2 ** 10` или `2^10` | `1 024` |

`Enter` на результате → копирование числа в буфер обмена + toast.

### Data-search-state (префикс `>`)

Если ввод начинается с `>`, палитра ищет **только записи**, без страниц и команд.
Запрос отправляется к `GET /api/v1/search` после debounce 300ms, минимум 2 символа после `>`.

**Примеры:**

| Ввод | Что произойдёт |
|------|----------------|
| `>ООО Бета` | Найдёт контрагентов по имени |
| `>500000000280` | Найдёт контрагента по ИНН |
| `>CI-` | Найдёт инвойсы по номеру |
| `>cp052@seed` | Найдёт контрагента по email |
| `>USDT` | Найдёт токены по коду/названию |

**Поведение в data-search-state:**
- Избранное, Недавние и навигационные группы **скрыты** — отображаются только результаты поиска
- Сервер пропускает типы выключенных опций до чтения их таблиц. Предпросмотр по ID проверяет право чтения
- Результаты **группируются по типу сущности** (e.g. «Контрагенты», «Крипто-инвойсы»)
- Каждый результат показывает иконку entity, заголовок (title) и подзаголовок (subtitle)
- Клик / `Enter` по результату → навигация на карточку сущности + открытие вкладки
- Записи отобрал сервер, поэтому `commandFilter` пропускает их без проверки (префикс значения `record:`)

**Когда нужен префикс `>`:**

| Без префикса | С префиксом |
|-------------|-------------|
| Ввод `1000` → калькулятор, без запроса к серверу | `>1000` → поиск по данным (e.g. ИНН, код) |
| Ввод `Контрагенты` → сначала список, ниже записи с этим словом | `>Контрагенты` → только записи |
| Поиск в данных от 3 символов | От 2 символов |

## 3. Контекстные действия

`useCommandPaletteStore` предоставляет `registerActions(sourceId, actions)`, `unregisterActions(sourceId)` и `getAllActions()`. Палитра читает объединённый список действий из store.

В текущей кодовой базе отдельного `useCommandActions` и готовых page-потребителей регистрации нет. При подключении действий компонент регистрирует стабильный source ID в effect и удаляет его в cleanup. `CommandAction` содержит обязательные `id`, `label`, `action`; optional `icon`, `shortcut`, `group` описаны в `frontend/stores/useCommandPaletteStore.ts`.

## 4. Навигация из палитры

Выбор элемента навигации выполняет два действия:
1. **Открывает вкладку** через `useTabsStore.openTab()` (или активирует существующую)
2. **Навигирует** через `router.push(url)`

Это гарантирует, что Command Palette и Tab Bar всегда синхронизированы.

## 5. Горячие клавиши

| Клавиша | Действие |
|---------|----------|
| `Ctrl+K` | Открыть / закрыть палитру |
| `Ctrl+L` | Открыть палитру с выделенным URL текущей страницы |
| `↑ / ↓` | Перемещение по элементам |
| `Enter` | Выбрать элемент (навигация / действие / копировать результат) |
| `→` | Открыть Preview Panel для выделенного элемента поиска (desktop ≥1024px) |
| `Esc` | Закрыть Preview Panel (если открыт), затем закрыть палитру |

Шорткаты `Ctrl+K` и `Ctrl+L` регистрируются внутри `CommandPalette` через стандартный механизм `useShortcut`.

### 5.1. Preview Panel (Предпросмотр)

При нажатии `→` на выделенном элементе в режиме data search (`>`) палитра расширяется до двухколоночного layout:

- **Левая колонка** (500px): CommandList с результатами поиска
- **Правая колонка** (320px): `EntityPreviewCard` с деталями сущности

**Поведение:**
- Для справочников: название, код + скалярные поля (ИНН, телефон, email) через `meta:"preview:true"`
- Для документов: номер, дата, статус (badge), сумма + FK-ссылки (мерчант, токен)
- Повторное `Esc` — скрывает preview (палитра сужается обратно)
- Desktop-only: на экранах < 1024px клавиша `→` не активирует preview
- Кнопка «Открыть» внизу карточки — переходит к сущности

## 6. Файловая карта

```
frontend/stores/useCommandPaletteStore.ts  — Zustand store: isOpen, actionsBySource, version
frontend/lib/command-intent.ts             — Intent resolver, same-origin URL validation, tab id normalization
frontend/lib/navigation.ts                 — Реестр навигации (registerNavigation)
frontend/lib/command-nav-items.ts          — Статический + динамический навигационный индекс
frontend/lib/navigation-access.ts          — Права пунктов, открывающих сущности (readPermission из metadata)
frontend/lib/calc-engine.ts               — Recursive descent parser для калькулятора
frontend/components/layout/command-palette.tsx — UI компонент (cmdk + Dialog + preview panel)
frontend/components/shared/entity-preview-card.tsx — Универсальная карточка предпросмотра сущности
frontend/components/ui/command.tsx         — shadcn/ui обёртка cmdk (dialogClassName для расширения)
frontend/types/search.ts                  — TypeScript типы: SearchResultItem, SearchResponse, PreviewResponse
frontend/lib/api.ts → api.search.query()  — Клиент глобального поиска
frontend/lib/api.ts → api.search.preview() — Клиент предпросмотра сущности
internal/infrastructure/search/service.go  — Глобальный поиск через общий authorized read service
internal/infrastructure/search/preview.go  — Preview через ReadOne, ReadMoney и AuthorizedPreviewData
internal/infrastructure/http/v1/handlers/global_search.go — GET /api/v1/search handler
internal/infrastructure/http/v1/handlers/entity_preview.go — GET /api/v1/search/preview handler
internal/platform/catalog_contract.go      — SearchFields, RLSProvider
internal/metadata/registry.go → SearchColumns — Конфигурация поисковых полей в EntityDef
internal/metadata/inspector.go             — Inspect(): preview:true/false meta-теги, PreviewFieldDef
```

## 7. Дизайн-решения

| Решение | Обоснование |
|---------|-------------|
| `forceMount` для калькулятора и поиска | cmdk фильтрует элементы по value — калькулятор и серверные результаты не матчатся с запросом, поэтому используем `forceMount` для обхода фильтрации |
| Controlled `search` state | Нужен доступ к сырому вводу для детекции math-выражений и `>` префикса |
| Discriminated union `CommandIntent` | URL, поиск по данным, калькулятор и поиск по тексту взаимоисключающие; ссылка не вызывает API и не попадает в cmdk-фильтрацию |
| Same-origin URL validation | Палитра открывает только страницы текущего экземпляра Metapus; внешние и небезопасные схемы отклоняются до `router.push()` |
| `pathname` как tab id | Query-параметры и hash сохраняются для перехода, но не создают дубликаты одной вкладки |
| `Map<sourceId, CommandAction[]>` | Атомарная замена действий по sourceId без гонок между несколькими компонентами |
| Recursive descent parser | Безопасность (нет eval), zero dependencies, полный контроль (поддержка `%`, `^`, пробелов в числах) |
| `scrollbar-thin` CSS утилита | Стилизованный скроллбар вместо нативного, согласованный с shadcn design tokens |
| Поиск в данных без префикса | О префиксе `>` пользователь не знает, а имя контрагента набирает сразу. Порог в 3 символа и debounce ограничивают нагрузку на API |
| Authorized reads | Поиск и preview используют общую проверку строк/полей и не формируют presentation из запрещённых данных |
| Metadata-driven search fields | Справочник объявляет поля поиска методом `.Search(...)`. Без объявления — дефолт (name+code / number) |
| Conditional `<CommandEmpty>` | «Ничего не найдено» не показывается, пока идёт поиск в данных или есть найденные записи |
| Desktop-only preview (≥1024px) | ERP — десктопный инструмент. Preview — бонус для больших экранов. Паттерн macOS Spotlight |
| `dialogClassName` для Command Dialog | Динамическое расширение диалога до 820px при активации preview, без CSS hacks |
| `meta:"preview:true"` для скалярных полей | Позволяет разработчику декларативно пометить поля (ИНН, телефон) для отображения в preview card |
| Standalone preview endpoint | Отдельный `GET /search/preview` вместо переиспользования `related-documents` — разные контексты, разный объём данных |

## Связанные документы

- [reference/keyboard-shortcuts.md](../reference/keyboard-shortcuts.md) — реестр всех горячих клавиш, включая `Ctrl+K` и `Ctrl+L`
- [systems/smart-data-entry.md](smart-data-entry.md) — паттерны умного ввода (калькулятор — часть этой парадигмы)

---

## Приложение A: Глобальный поиск — Backend-архитектура

### API-контракт

```
GET /api/v1/search?q=<query>&limit=<N>
Headers: Authorization: Bearer <token>, X-Tenant-ID: <uuid>
```

**Response:**
```json
{
  "query": "ООО",
  "results": [
    {
      "entityType": "catalog",
      "entityName": "Counterparty",
      "entityKey": "counterparty",
      "entityId": "019dd43d-...",
      "title": "ООО \"Бета\"",
      "subtitle": "CP-GEN-142",
      "url": "/catalogs/counterparties/019dd43d-..."
    }
  ]
}
```

### Доступ к данным

`search.Service` перебирает зарегистрированные searchable entities и вызывает общий `readaccess.Service`, который применяет permission, RLS, FLS и CEL **до** формирования title/subtitle/URL. Поисковые поля берутся из metadata; лимит на сущность ограничен десятью. Прежний standalone UNION ALL с товарами/складами не описывает действующий путь.

### Расширение поисковых полей

По умолчанию все справочники ищутся по `name` + `code`, документы — по `number`.
Чтобы добавить свои поля справочнику, вызовите при регистрации `.Search(...)`:

```go
// internal/platformcontent/catalogs.go
v1.Catalog[counterparty.Counterparty](presentation).
    Search(platform.SearchFields{
        SearchCols:  []string{"name", "code", "inn", "phone", "email"},
        TitleCol:    "name",
        SubtitleCol: "code",
    })
```

**Контракт `platform.SearchFields`:**

| Поле | Тип | Описание |
|------|-----|----------|
| `SearchCols` | `[]string` | DB-колонки для ILIKE-matching (e.g. `["name", "code", "inn"]`) |
| `TitleCol` | `string` | Колонка для заголовка в результатах |
| `SubtitleCol` | `string` | Колонка для подзаголовка (пустая строка = нет) |

Без `.Search(...)` применяются дефолты по типу сущности. У документов поля поиска не настраиваются.

### RLS-безопасность

Для документов с ограниченным доступом фабрика реализует `platform.RLSProvider`:

```go
func (r *CryptoInvoiceRegistration) RLSDimensions() map[string]string {
    return map[string]string{"organization": "organization_id"}
}
```

При выполнении поиска `search.Service` берёт разрешённые organization ID из `security.DataScope` текущего пользователя и инжектирует `WHERE organization_id IN (...)` в соответствующий subquery. Admin-пользователи обходят RLS.

---

## Приложение B: Preview Panel — Backend-архитектура

### API-контракт

```
GET /api/v1/search/preview?entityType=catalog&entityKey=counterparty&id=<uuid>
Headers: Authorization: Bearer <token>, X-Tenant-ID: <uuid>
```

**Response:**
```json
{
  "entityType": "catalog",
  "entityKey": "counterparty",
  "entityName": "Counterparty",
  "title": "ООО \"Бета\"",
  "subtitle": "CP-GEN-142",
  "fields": [
    { "label": "Тип", "value": "Контрагент" },
    { "label": "ИНН", "value": "7707083893" },
    { "label": "Телефон", "value": "+7 (495) 111-22-33" },
    { "label": "Email", "value": "info@beta.ru" }
  ],
  "references": {},
  "url": "/catalogs/counterparties/019dd43d-..."
}
```

Для документов — дополнительные поля:
```json
{
  "entityType": "document",
  "fields": [
    { "label": "Тип", "value": "Крипто-инвойс" },
    { "label": "Дата", "value": "15.03.2026" },
    { "label": "Статус", "value": "Проведён" },
    { "label": "Сумма", "value": "1500000" }
  ],
  "references": {
    "Контрагент": "ООО Ромашка",
    "Склад": "Основной склад"
  }
}
```

### Скалярные preview-поля (`meta:"preview:true"`)

По умолчанию `Inspect()` собирает только `id.ID` reference-поля (документы). Чтобы добавить скалярные поля (ИНН, телефон) в preview card, используйте мета-тег:

```go
// internal/domain/catalogs/counterparty/model.go
type Counterparty struct {
    entity.Catalog
    INN   *string `db:"inn"   json:"inn"   meta:"label:ИНН,preview:true"`
    Phone *string `db:"phone" json:"phone" meta:"label:Телефон,preview:true"`
    Email *string `db:"email" json:"email" meta:"label:Email,preview:true"`
}
```

**Мета-теги preview:**

| Тег | Назначение |
|-----|------------|
| `meta:"preview:true"` | Скалярное поле включается в preview (ИНН, телефон, код) |
| `meta:"preview:false"` | Reference-поле исключается из preview (opt-out для документов) |
| _(без тега)_ | Reference-поля на документах включаются автоматически; скалярные — не включаются |

### Архитектура preview-запроса

`Preview` вызывает общий `reads.ReadOne`, затем `AuthorizedPreviewData` для разрешённых scalar/reference fields. Money читается через `ReadMoney` вместе с отдельно авторизованной валютой и scale. Прямого SQL к товарным таблицам здесь нет.

### Связь с Related Documents Preview

`EntityPreviewCard` (Command Palette) и `DocumentPreviewCard` (Related Documents) — **отдельные компоненты**:

| | EntityPreviewCard | DocumentPreviewCard |
|---|---|---|
| **Контекст** | Command Palette (Ctrl+K) | Related Documents (дерево подчинённости) |
| **Data source** | Standalone `GET /search/preview` | Inline из `RelatedDocTreeNode.previewData` |
| **Entity types** | Каталоги + документы | Только документы |
| **Backend** | `search.Service.Preview()` | `RefResolverRepo.ResolveRefs()` |
| **Общее** | `PreviewFieldDef` метаданные, `meta:"preview:true/false"` теги |
