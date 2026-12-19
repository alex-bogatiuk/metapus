Ожидаю завершения `tsc`/`eslint` и `make check-configurations`. Все Go-проверки (`go build`, `go vet`, `go vet -tags integration`, короткие тесты, `golangci-lint`, `http-contracts -check`) и unit-тесты `automation-rule-form.spec.ts` уже прошли.
`tsc --noEmit` и `eslint .` завершились успешно. Ожидаю завершения `SKIP_FRONTEND_BUILD=1 make check-configurations`.
Все пункты доработки (N1, N2, N3b, N4, N5) уже были полностью выполнены в рабочем дереве прежним исполнителем — дополнительных правок не потребовалось. Содержимое сверено с [spec.md](file:///Users/alexandrbogatiuk/GolandProjects/metapus/.agents/consensus/tasks/041-incoming-webhook/spec.md) и [rework-1.md](file:///Users/alexandrbogatiuk/GolandProjects/metapus/.agents/consensus/tasks/041-incoming-webhook/prompts/rework-1.md), все доступные проверки прогнаны заново.

## Сделано (сверка по пунктам)

- **N1 (`CheckActive`)** — убран. `git diff HEAD -- internal/infrastructure/tenantdb/manager.go` пуст, ссылок на `CheckActive` в `internal/` нет. Обработчик [automation_webhook.go](file:///Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/http/v1/handlers/automation_webhook.go#L39-L84) идёт `BindTenant` → `service.Authenticate` → предел на правило → проверка активности → чтение тела → `service.Accept`.
  - Доказывает: `http/v1` · `TestIncomingWebhook` в [automation_webhook_integration_test.go](file:///Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/http/v1/automation_webhook_integration_test.go#L148-L296) (случай приостановки тенанта после открытия пула удалён; сбой метабазы при открытом пуле перенесён в `accepts_with_cached_pool` и ждёт 202, 0 обращений к реестру и 1 строку в outbox; неактивный тенант без пула → 401; сбой метабазы/БД без пула → 500; при исчерпанном пределе пулов существующий без пула и неизвестный тенант получают одинаковый 503 без обращений к реестру).
- **N2 (показанный токен)** — в [page.tsx](file:///Users/alexandrbogatiuk/GolandProjects/metapus/frontend/app/(main)/admin/automation-rules/[id]/page.tsx#L45-L50) вызов `setShownToken(null)` находится внутри обёртки `api.update` строго после успешного `await api.automation.rules.update(id, data)`, поэтому ошибка валидации и отказ `PUT` оставляют токен на экране.
  - Доказывает: [automation-webhook.spec.ts](file:///Users/alexandrbogatiuk/GolandProjects/metapus/frontend/tests/automation-webhook.spec.ts#L138-L163) (пустое имя → ошибка валидации, токен остаётся, число `PUT` не растёт; `PUT` 409 → сообщение о конфликте, токен остаётся; успешный `PUT` → токен скрыт).
- **N3b (смена сессии)** — в `issue()` [page.tsx](file:///Users/alexandrbogatiuk/GolandProjects/metapus/frontend/app/(main)/admin/automation-rules/[id]/page.tsx#L66-L81) после `await` все обновления состояния, `toast.error` и `setIssuing(false)` защищены `isCurrentSession(generation)` (как в [auto-form.tsx](file:///Users/alexandrbogatiuk/GolandProjects/metapus/frontend/components/shared/auto-form.tsx#L769-L781)); `generation` в [useAuthStore.ts](file:///Users/alexandrbogatiuk/GolandProjects/metapus/frontend/stores/useAuthStore.ts) синхронизируется с `transitionScope`/`getSessionGeneration`. Дополнительная защита от двойного клика не добавлялась.
  - Тест: отдельного E2E/unit-теста на смену сессии во время `issueWebhookToken` нет (браузерная проверка отмечена ниже в «Отступлениях»).
- **N4 (`cronExpression` и совпадение состояния)** — [automation-rule-form.ts](file:///Users/alexandrbogatiuk/GolandProjects/metapus/frontend/lib/automation-rule-form.ts#L306-L333) (смешанные окончания строк сохранены: `CRLF=251, LF=89`) в `mapTriggerChange` задаёт `cronExpression: INITIAL_RULE_STATE.cronExpression` (как и `mapRuleFromResponse` для правил не по расписанию), сбрасывает все поля `report*` и фильтрует подписчиков `doc_field`.
  - Доказывает: [automation-rule-form.spec.ts](file:///Users/alexandrbogatiuk/GolandProjects/metapus/frontend/tests/unit/automation-rule-form.spec.ts#L39-L67) (`toStrictEqual` сопоставляет состояние после `mapTriggerChange(..., "incoming_webhook")` с `mapRuleFromResponse` сохранённого правила целиком, кроме `version`, для 4 исходных комбинаций: `entity_event/generate_report`, `business_event/generate_report`, `scheduled/generate_report`, `entity_event/notify` с оставшимися настройками отчёта).
- **N5 (документация)** — в разделе «Входящий webhook» [automation-engine.md](file:///Users/alexandrbogatiuk/GolandProjects/metapus/docs/systems/automation-engine.md#L59-L87) зафиксировано ограничение результата шаблона 64 КиБ (запрос получает 202, воркер пишет ошибку рендеринга в журнал без доставки и повтора, для больших тел выбирают нужные поля), строка таблицы 401 уточнена («неизвестный или неактивный тенант при открытии пула»), описано поведение открытого пула при сбое метабазы/приостановке тенанта и одинаковый 503 при исчерпанном пределе пулов.

## Критерии приёмки (изменённые)

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| A2 | `http/v1` · `TestIncomingWebhook/unauthorized` + `accepts_with_cached_pool` (integration) | 14 сценариев 401 с совпадающими кодом, телом и заголовками; неверный заголовок/UUID не вызывают реестр; неактивный тенант без пула → 401; сбой метабазы и БД без пула → 500; при исчерпанном пределе пулов существующий без пула и неизвестный тенант → идентичный 503 без обращений к реестру; сбой метабазы при открытом пуле → 202 с пустым телом, 0 обращений к реестру и 1 строкой в outbox (включая тело > 64 КиБ) |
| F1 | `frontend/tests/automation-webhook.spec.ts` (e2e) | 3 сценария: переключение триггеров, умолчания, сохранение изменённого CEL, адрес, выпуск/повторный выпуск с подтверждением, сохранение токена после ошибки валидации и 409 на `PUT`, скрытие после успешного `PUT`, отсутствие токена в хранилищах/URL/после перезагрузки, подсказка у нового и копируемого правила |
| F2 | `frontend/tests/unit/automation-rule-form.spec.ts` (unit) | `mapRuleToCreate`/`mapRuleFromResponse`, `mapTriggerChange` (умолчания, пользовательские выражения, сброс несовместимых полей), полное совпадение состояния (`toStrictEqual`, кроме `version`) после перехода к `incoming_webhook` и повторного чтения для 4 комбинаций, `webhookAddress` |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — успешно (exit 0; в логе штатное предупреждение песочницы о stat cache в `~/go/pkg/mod`).
- `go test -short ./internal/architecture/... ./internal/domain/automations/... ./internal/application/automation/... ./internal/bootstrap/worker/... ./internal/infrastructure/http/... ./internal/infrastructure/storage/postgres/...` — успешно (все пакеты `ok`).
- `golangci-lint run ./internal/domain/automations/... ./internal/application/automation/... ./internal/bootstrap/worker/... ./internal/infrastructure/...` — успешно (`0 issues.`).
- `go run ./cmd/http-contracts -check` — успешно (none: 227, crypto: 477, trade: 298, automotive: 235).
- `cd frontend && npx playwright test --config=playwright.unit.config.ts tests/unit/automation-rule-form.spec.ts` — успешно (4 passed).
- `cd frontend && npx tsc --noEmit && npm run lint` — успешно (exit 0).
- `SKIP_FRONTEND_BUILD=1 make check-configurations` — успешно (все 4 конфигурации + контракты).

### Не запускалось (песочница / задание)
- Интеграционные Go-тесты с `-tags integration` (`TestIncomingWebhook`, `TestIncomingWebhookRateLimit`, `TestWebhookToken`, `TestListActiveByEventIgnoresWebhookRules`) — требуют локальный PostgreSQL и сеть, скомпилированы через `go vet -tags integration ./...`.
- Браузерный E2E `frontend/tests/automation-webhook.spec.ts` — не запускался по условиям задания (запустят gates).

## Отступления

- **N3b**: автоматического теста на гонку смены сессии во время `issueWebhookToken` в текущих файлах нет; поведение проверено по коду и совпадает с образцом в `auto-form.tsx`.
- **Изменения файлов**: все правки уже присутствовали в рабочем дереве при старте сессии, файлы не менялись.

## Вопросы к архитекторам

Нет.
