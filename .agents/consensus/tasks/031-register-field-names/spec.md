# 031 — Единые имена полей регистров: JSON-имена в `/meta` и CEL

> План: `docs/systems/auth-security.md`, раздел 4 (правило имён CEL), замечание пользователя после коммита `8a74a474` · Статус: agreed

## Зачем
Коммит `8a74a474` закрепил правило: в CEL-выражении `doc.<поле>` поле называется одним именем — тем, что даёт ему `/meta`. У справочников и документов это JSON-имя API (`doc.isoCode`), а у регистров накопления — колонка (`doc.counterparty_id`, `doc.record_type`): так их назвал срез 030 (`registermeta.Describe`, `Name = Column`). Для этого в CEL пришлось завести особый режим регистров (`security.ByColumn`). Пользователь требует единый подход во всех сущностях: поле регистра называется в `/meta` и в CEL своим JSON-именем, как у справочника и документа. Колонка остаётся идентификатором прав на поля (FLS, `policyKey`) и полей отчётов — как у всех сущностей.

## Что входит
- **Схема регистра.** У поля регистра (`accumulation.Field`) появляется JSON-имя (`JSON string`) из тега `json` поля движения (имя до запятой; `omitempty` и прочие опции допустимы). `NewSchema` считает проблемой описания:
  - измерение или ресурс без JSON-имени: нет тега `json`, `json:"-"`, пустое имя;
  - совпадение JSON-имени с JSON-именем другого измерения или ресурса;
  - совпадение JSON-имени с JSON-именем любого поля `entity.MovementBase` (`lineId`, `recorderId`, `recorderType`, `recorderVersion`, `period`, `recordType`, `createdAt`) и с зарезервированным логическим именем `recorder`;
  - колонка `recorder` (логическое поле метаданных) — тоже зарезервирована.
  Каждая причина — отдельное сообщение с именем Go-поля.
- **`/meta` регистра** (`registermeta.Describe`): `FieldDef.Name` — JSON-имя, `DBColumn` — колонка. Заголовочные поля: `period`, `recordType` (у регистра остатков), логическое `recorder` (`DBColumn: "recorder"`, над `recorder_type`/`recorder_id`) остаётся одним полем для отчётов и FLS. `PolicyKey` (после `Registry.Register`) — колонка.
- **CEL у регистра — JSON-имена, как у всех.** Удалить `security.ByColumn` и режим имён в `cel_engine.go`, ветку `def.Register != nil` в `PolicyProjection` (`internal/infrastructure/storage/postgres/policy_projection.go`) и `docFieldsOf` в `handlers/policy_rule.go`. Вкладка «Движения» (`readaccess/movements.go`) передаёт движение в `Evaluate` как есть. В `doc` движения регистратор — `recorderId` и `recorderType` (поля `MovementBase`); `doc.recorder` не существует и при сохранении отклоняется.
- **Словарь полей правила для редактора.** Редактор правил и песочница берут поля `doc.*` не из `/meta`, а из сервера — ровно те, что принимает сохранение:
  - `GET /api/v1/security/rules/fields/:entity` (под той же защитой, что прочие маршруты `/security/rules`) → `{"fields":[{"name","type","label"}], "sample":{…}}`.
  - `fields` — `security.DocFields` модели сущности (для `*` — 400: у правила на все сущности словаря нет), в порядке полей модели. `type` — по Go-типу значения (`string`, `int`, `double`, `bool`, `timestamp`, `list`; идентификаторы — `string`). `label` — подпись поля `/meta` с тем же `Name`, если есть.
  - `sample` — `doc` нулевой модели, построенный тем же `security.entityToCELMap` (экспортировать функцию построения образца, например `security.DocSample(model)`), так что песочница проверяет выражение на тех же ключах, что сервер.
  - Неизвестная сущность — 404 (или 400 по образцу `checkExpression`: единообразно с `docFields`).
  - DTO в `internal/infrastructure/http/v1/dto/policy_rule.go`, маршрут регистрируется в контрактах, `go run ./cmd/http-contracts` перегенерирован.
  - Фронтенд (`useSecurityPolicyRules.ts`, `api/security.ts`): `ruleFields` и `sandboxFields` — из этого маршрута, образец песочницы — `sample`. `/meta/:name/mock` редактор правил больше не вызывает.
- **SDK 7.0.0.** Обязательный тег `json` у полей движения меняет контракт `accumulation.New` (раньше допустимое объявление теперь паникует) — несовместимо, по дорелизному правилу сразу мажорная версия: `sdk.APIVersion = "7.0.0"`, `APIVersion()` всех конфигураций — `"7.0.0"`, тест версии в `pkg/sdk`, запись в `docs/sdk/CHANGELOG.md`.
- **Фикстуры.** Все объявления движений регистров (конфигурации, `cmd/scaffold` — в т.ч. шаблоны генератора, тесты `internal/...`) получают теги `json`. Отрицательные фикстуры сохраняют свою единственную причину ошибки (добавить им `json`, чтобы новая проверка не подменила проверяемую причину).
- **Потребители** `FieldDef.Name` регистров, полагавшиеся на `Name == Column`, переходят на `DBColumn`/`PolicyKey`. Astra статически не нашла таких в отчётах, XLSX и на фронтенде; исполнитель подтверждает поиском и тестами.
- **Тесты среза 030**, где CEL регистра написан колонкой (`doc.record_type`), переходят на JSON-имена (`doc.recordType`).
- **Документация:** `auth-security.md`, `posting-engine.md`, `docs/sdk/CHANGELOG.md`.

## Что не входит
- Ключи полей отчётов по регистрам (`lot`, `quantity_opening`, `<валюта>_code`, `recorder` …) не меняются: поля отчётов у всех сущностей называются колонками.
- FLS регистров по-прежнему по колонкам (`policyKey` = `DBColumn`). Хранимые политики не меняются.
- `doc.recorder` в CEL не вводится; составные ссылки в CEL справочников и документов — вне среза.
- `/meta/:name/mock` не меняется (у него остаются другие потребители, если есть; редактор правил его больше не использует).
- Правила автоматизации не меняются: они уже на JSON-именах.

## Решения
- **Источник JSON-имени** — тег `json` поля движения, разобранный в `accumulation.NewSchema` рядом с `db`. Альтернатива «camelCase от имени Go-поля» отвергнута: CEL в памяти и SQL отчётов берут имя из тега, и имя `/meta` должно совпасть с ним.
- **Уникальность.** CEL и SQL-проекция складывают поля в карты по имени: два поля с одним JSON-именем дали бы правилу чужое значение. Поэтому совпадения — ошибка описания, а не перезапись.
- **Одно правило имён CEL** без режимов: `security.DocFields(model)` — JSON-имена полей модели; модель регистра — `s.MovementZero()`. Ни у одной сущности колонка в `doc.*` не работает.
- **Словарь редактора с сервера**, а не из `/meta`: `/meta` описывает поля для форм, отчётов и FLS (логический `recorder`, вычисляемые поля), `doc` — модель Go. Один серверный источник (`DocFields`) для проверки при сохранении, подсказок и образца песочницы убирает расхождение без преобразований имён на фронтенде. У оборотного регистра `recordType` в `doc` есть (поле `MovementBase`), хотя `/meta` его не публикует, — словарь это честно показывает.
- **FLS** не затрагивается по сути: `metadata.Registry.Register` проставляет `PolicyKey = DBColumn`.

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции, существующие данные | схема таблиц регистров не меняется; хранимые CEL-правила регистров с колонками перестанут сохраняться и вычисляться — продакшн-данных нет (MVP), сидов правил нет (`grep` по `db/` пуст) |
| HTTP API и контракты | меняются значения `name` полей регистров в `GET /meta`, `/meta/:name/filters`, `/meta/:name/mock`; новый маршрут `GET /security/rules/fields/:entity` с DTO — контракты перегенерировать |
| Формы и списки фронта | у регистров нет форм; редактор правил берёт поля и образец с нового маршрута; матрица FLS пишет `policyKey` (колонку) — без изменений |
| Права: роли, FLS, RLS | FLS и RLS регистров по колонкам — без изменений; CEL регистров — JSON-имена; новый маршрут под защитой `/security` (право администратора безопасности) |
| Фильтры, поиск в списке | `/meta/:name/filters` регистра отдаёт JSON-имена; списков регистров нет — исполнитель подтверждает поиском потребителей |
| Поиск ссылок и связанные документы | не затрагивает: регистр не источник ссылок (`TestRegisterIsNotAReferenceSource`) |
| Удаление помеченных | не затрагивает: `typed_guard` пропускает регистры |
| Загрузка и выгрузка XLSX | не затрагивает: выгрузка отчётов регистров по колонкам отчёта (`TestTradeRegisterReports`) |
| Проведение, регистры | запись движений не меняется; `NewSchema` строже (JSON-имя, уникальность) — все регистры и фикстуры обновляются |
| Хуки, outbox, автоматизации | не затрагивает |
| Отчёты и дерево полей | ключи полей отчётов не меняются; CEL-правила регистра в SQL отчёта — по JSON-именам |
| Печатные формы | не затрагивает |
| Транзакции и конкурентная запись | не затрагивает |
| Многоарендность | не затрагивает |
| `pkg/sdk` | несовместимое изменение контракта `accumulation.New` → `APIVersion` 7.0.0, все конфигурации, CHANGELOG |

## Файлы
| Файл | Что |
|---|---|
| `internal/domain/registers/accumulation/schema.go` | `Field.JSON`; проверки JSON-имени и уникальности |
| `internal/infrastructure/reporting/registermeta/registermeta.go` | `Name` — JSON-имя, `DBColumn` — колонка; `recordType` |
| `internal/core/security/cel_engine.go` | удалить `ByColumn`; экспорт образца `doc` |
| `internal/infrastructure/storage/postgres/policy_projection.go` | удалить ветку регистра |
| `internal/infrastructure/http/v1/handlers/policy_rule.go` | удалить `docFieldsOf`; обработчик словаря полей |
| `internal/infrastructure/http/v1/dto/policy_rule.go`, `routes_system.go` | DTO и маршрут словаря |
| `internal/application/readaccess/movements.go` | `Evaluate` без `ByColumn` |
| `frontend/hooks/useSecurityPolicyRules.ts`, `frontend/lib/api/security.ts` | поля и образец с нового маршрута |
| `pkg/sdk/sdk.go`, `pkg/sdk/sdk_test.go`, `configurations/*/content/configuration.go` | 7.0.0 |
| объявления движений: конфигурации, `cmd/scaffold`, тестовые фикстуры | теги `json` |
| тесты 030 с `doc.record_type` | на `doc.recordType` |
| `docs/systems/auth-security.md`, `docs/systems/posting-engine.md`, `docs/sdk/CHANGELOG.md` | документация |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | Поле регистра несёт JSON-имя; без него и при совпадении схема не строится | `accumulation` · `TestSchemaFieldJSONNames` | измерение, ресурс, составное измерение — JSON-имя из тега, `json:"x,omitempty"` → `x`. Отдельные подтесты-отказы: нет тега, `json:"-"`, пустое имя, два поля с одним именем, имя `recordType`, имя `recorderId`, имя `recorder`, колонка `recorder` — каждая ошибка `NewSchema` называет поле |
| 2 | `/meta` регистра называет поля JSON-именами; `PolicyKey` — колонка | `registermeta` · `TestDescribeNamesFieldsByJSON` | регистр остатков с многословным измерением: `period`, `recorder`, `recordType`, измерения и ресурсы — JSON-имена; `DBColumn` — колонки. После `Registry.Register`: `PolicyKey` — колонки, `FieldPolicyVocabulary` регистра — колонки |
| 3 | HTTP-контракт `/meta` регистра | `v1` · `TestRegisterMetadataContract` (новый, unit) | через маршруты `/meta`: `GET /meta/:name` регистра с многословным измерением — `name=organizationId`, `policyKey=organization_id`, ключа `column`/`DBColumn` в JSON нет; `/meta/:name/filters` — ключ по JSON-имени; профиль с `["*","-organization_id"]` сохраняется, с `["*","-organizationId"]` — 400 |
| 4 | CEL регистра в памяти — JSON-имена | `security` · `TestPolicyEngine_RegisterMovementDocNamesJSON` (вместо `TestPolicyEngine_RegisterDocNamesColumns`) | модель с `MovementBase` и многословным измерением: `doc.recordType == 'expense'` вычисляется и даёт `true`/`false` на двух движениях; `doc.record_type` — ошибка вычисления (проверяется отдельно от отказа правила); `DocFields` — только JSON-имена |
| 5 | CEL регистра в SQL отчёта — JSON-имена | `compiler` · `TestRegisterReportFieldPolicyAndCEL` (integration) | `doc.recordType == 'expense'` и `doc.lot == 'L1'` отбирают ровно ожидаемые строки (точный набор), как раньше `doc.record_type`; правило `doc.record_type` → 403 `REPORT_POLICY_UNSUPPORTED` |
| 6 | Вкладка «Движения» применяет CEL регистра по JSON-имени | `v1` · `TestDocumentMovementsRegisterAccess` (integration) | правило по многословному измерению (`doc.organizationId == '<A>'`, deny) на движениях двух организаций: остаётся точно движение B, движение A скрыто — разрешённая строка видна (не fail-closed на всё) |
| 7 | Сохранение правила регистра — только JSON-имена | `handlers` · `TestPolicyRuleNamesDocumentFieldsByJSONName` | модель регистра с `MovementBase`: `validate` — `valid=true` для `doc.organizationId`, `doc.recordType`, `doc.recorderType`; `valid=false` для `doc.organization_id`, `doc.record_type`, `doc.recorder`. `POST` и `PUT` правила с колонкой — 400; `POST` с JSON-именем — 201 через тестовый репозиторий (fake `PolicyRuleRepository`) |
| 8 | Словарь полей правила с сервера | `handlers` · `TestPolicyRuleFieldsEndpoint` (новый) | `GET /security/rules/fields/<регистр>` — поля ровно `DocFields` модели с типами и подписями `/meta`, `sample` с теми же ключами; каждое имя из `fields` проходит `validate`; для справочника — JSON-имена, вычисляемое поле без колонки, которого нет в модели, отсутствует; `*` — 400; неизвестная сущность — ошибка |
| 9 | Редактор правил берёт поля и образец с сервера | `frontend` unit · `tests/unit/security-rule-fields.spec.ts` (новый) | `api.security.rules.fields(entity)` разбирает ответ по сгенерированной схеме; хук/функция, строящая подсказки, использует `fields`, песочница — `sample` |
| 10 | FLS регистров по колонкам не изменились | `TestRegisterReportFieldPolicyAndCEL`, `TestDocumentMovementsRegisterAccess`, `TestFieldPolicyFromEditorHidesMultiWordFields` (integration) | политика `["*","-<колонка>"]` регистра по-прежнему скрывает ресурс/измерение |
| 11 | Отчёты и выгрузка регистров не изменились | `configurations/trade/content` · `TestTradeRegisterReports` (integration) | ключи колонок и XLSX как в 030 |
| 12 | SDK 7.0.0 | `pkg/sdk` · тест версии; `configurations/*/content` тесты конфигураций | `APIVersion == "7.0.0"`, все конфигурации объявляют 7.0.0 и проходят `CheckAPIVersion` |
| 13 | Все регистры и фикстуры описаны | сборка конфигураций (`make check-configurations` / `scripts/ci/check-configurations.sh`), `cmd/scaffold` integration | `NewSchema` проходит у всех регистров; отрицательные фикстуры падают по своей причине |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/...
go test -short ./internal/... ./configurations/... ./cmd/... ./pkg/sdk/...
golangci-lint run ./internal/... ./pkg/... ./configurations/...
go run ./cmd/http-contracts -check
make check-configurations
(cd frontend && npx tsc --noEmit && npx eslint . && npx playwright test --config=playwright.unit.config.ts)
```

Интеграционные тесты — файл `integration` задачи (пакеты целиком, включая `cmd/scaffold`).

## Документация
- `docs/systems/auth-security.md`: в «Регистры накопления» — поля в выражении называются JSON-именами, как у всех сущностей; в разделе 4 — одно правило без исключения регистров, упоминание `security.ByColumn` удалить; описать маршрут словаря полей; регистратор в CEL — `recorderId`/`recorderType`.
- `docs/systems/posting-engine.md` (декларативные регистры): поле движения требует тег `json`, имена уникальны и не совпадают с полями `MovementBase` и `recorder`.
- `docs/sdk/CHANGELOG.md`: 7.0.0.
