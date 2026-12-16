## Сделано

- `accumulation/schema.go` — добавил `Field.JSON`, проверку обязательности и уникальности JSON-имён, резервирование имён `MovementBase` и `recorder`. Обновил фикстуры движений.
- `registermeta/registermeta.go` — перевёл имена полей `/meta` на JSON-имена. `DBColumn` и `PolicyKey` сохранил по колонкам.
- `cel_engine.go`, `policy_projection.go`, `movements.go` — удалил `security.ByColumn`. CEL в памяти и SQL использует единые JSON-имена.
- `handlers/policy_rule.go`, DTO и маршруты — добавил `GET /api/v1/security/rules/fields/:entity` со словарём полей и образцом нулевой модели. Перегенерировал HTTP-контракты.
- `useSecurityPolicyRules.ts`, `api/security.ts` — перевёл подсказки редактора и песочницу на новый маршрут.
- Поднял SDK и `APIVersion()` всех конфигураций до `7.0.0`.
- Обновил `auth-security.md`, `posting-engine.md`, `docs/sdk/CHANGELOG.md`.

Общий механизм остался в платформе. Конфигурации используют публичный SDK. Схемы БД и ключи отчётов не менялись.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `accumulation` · `TestSchemaFieldJSONNames` | Проверяет JSON-имена измерения, составного измерения и ресурса, обработку `omitempty`. Восемь отдельных отказов с проверкой имени Go-поля и причины ошибки. |
| 2 | `registermeta` · `TestDescribeNamesFieldsByJSON` | Проверяет `period`, `recorder`, `recordType`, многословное измерение и ресурс. После регистрации сравнивает `DBColumn`, `PolicyKey` и полный `FieldPolicyVocabulary` с колонками. |
| 3 | `v1` · `TestRegisterMetadataContract` | Через HTTP проверяет `organizationId`, `policyKey=organization_id`, отсутствие внутренних ключей колонок, JSON-имя фильтра. Профиль с исключением колонки сохраняется с 201, с JSON-именем возвращает 400. |
| 4 | `security` · `TestPolicyEngine_RegisterMovementDocNamesJSON` | На расходе и приходе `EvalExpression` возвращает соответственно `true` и `false`. Обращение к `record_type` даёт отдельную ошибку вычисления. Проверяется точный словарь `DocFields`. |
| 5 | `compiler` · `TestRegisterReportFieldPolicyAndCEL` | В PostgreSQL сравнивает точные наборы движений после правил по `recordType` и `lot`. Для `doc.record_type` проверяет 403 и `REPORT_POLICY_UNSUPPORTED`. |
| 6 | `v1` · `TestDocumentMovementsRegisterAccess` | Из трёх движений организаций A и B правило `deny` по `organizationId` оставляет ровно одно движение B, определяемое по уникальному примечанию. |
| 7 | `handlers` · `TestPolicyRuleNamesDocumentFieldsByJSONName` | Проверяет принятие `organizationId`, `recordType`, `recorderType` и отказ для `organization_id`, `record_type`, `recorder`. Через тестовый репозиторий проверяет POST 201, ошибочные POST и PUT 400. |
| 8 | `handlers` · `TestPolicyRuleFieldsEndpoint`<br>`security` · `TestDocSampleUsesZeroModel` | Сравнивает порядок, имена, типы и подписи полей регистра, ключи образца и `DocFields`. Каждое имя проходит `validate`. Проверяет справочник без вычисляемого поля, ошибки для `*` и неизвестной сущности, нулевые значения модели. |
| 9 | `frontend` · `security-rule-fields.spec.ts` | Проверяет вызов нового маршрута, разбор корректного ответа, отказ для некорректных данных, получение подсказок из `fields` и документа песочницы из `sample`. |
| 10 | `compiler` · `TestRegisterReportFieldPolicyAndCEL`<br>`v1` · `TestDocumentMovementsRegisterAccess`<br>`handlers` · `TestFieldPolicyFromEditorHidesMultiWordFields` | Проверяет ограничения отчёта, маскирование измерения движения и сохранение исключения `organization_id` через профиль с последующим чтением из БД. |
| 11 | `configurations/trade/content` · `TestTradeRegisterReports` | Существующий интеграционный тест отчётов, ключей колонок и XLSX прошёл без изменения ожиданий. |
| 12 | `pkg/sdk` · `TestCompatible`<br>`configurations/*/content` · `TestTradeKeepsTheConfigurationContract`, `TestCryptoKeepsTheConfigurationContract`, `TestAutomotiveKeepsTheConfigurationContract` | Проверяет версию `7.0.0`, совместимость и `CheckAPIVersion` через `sdktest.Check` для всех конфигураций. |
| 13 | `accumulation` · `TestSchemaNamesEveryMistake`, `TestNewPanicsOnAWrongDeclaration`<br>`configuration` · `TestTypedRefDeclaration`<br>`cmd/scaffold` · `TestAddOnMovementsPostWithTheBaseDocument`, `TestGeneratedModulesCompileAndMatchTheirHTTPContracts` | Отрицательные фикстуры сохраняют исходные причины отказа. Все конфигурации собираются, полный интеграционный пакет генератора проходит. |

## Проверки

| Команда | Результат |
|---|---|
| `go build ./...` | ✅ |
| `go vet ./...` | ✅ |
| `go vet -tags integration ./...` | ✅ |
| `go test -short ./internal/architecture/...` | ✅ |
| `go test -short ./internal/... ./configurations/... ./cmd/... ./pkg/sdk/...` | ✅ |
| `golangci-lint run ./internal/... ./pkg/... ./configurations/...` | ✅ 0 замечаний |
| `go run ./cmd/http-contracts -check` | ✅ Все четыре сборки |
| `make check-configurations` | ✅ `none`, `crypto`, `trade`, `automotive` |
| `cd frontend && npx tsc --noEmit && npx eslint . && npx playwright test --config=playwright.unit.config.ts` | ✅ 268 тестов |
| `go run ./cmd/integration-test ./internal/... ./configurations/... ./cmd/scaffold/...` | ✅ Все пакеты прошли с учётом повторных прогонов |
| `git diff --check` для изменённых файлов проекта | ✅ |

## Отступления

- Функциональных отступлений нет. В конфигурациях движения уже содержали необходимые теги `json`. В шаблонах `cmd/scaffold/templates` объявлений движений нет. Изменения потребовались в тестовых фикстурах.
- Первый полный интеграционный прогон прервался из-за нехватки места на диске и восстановления PostgreSQL. Автоматическое согласование очистки кэша Go и установки фронтенда не сработало (`approval request failed`). Ничего из этого не удалял.
- Пакеты `./configurations/trade/...` и `./cmd/scaffold/...` повторно прогнал целиком на отдельных временных PostgreSQL с хранением данных в памяти. Оба прогона успешны. Временные контейнеры удалены автоматически. Исходный `metapus-it-pg` завершил восстановление и принимает соединения.
- На диске после проверок осталось около **1,9 ГБ** свободного места.

Коммитов не создавал, ветку не менял, `.agents/consensus/` не изменял.

## Вопросы к архитекторам

Нет.