# 030 — ревью, цикл 1

Gates: r1 красные (`gates-r1.log`: `TestCompatible`, два теста прав на поля «Торговли»), r2 зелёные (`gates-r2.log`). Полный интеграционный прогон `cmd/integration-test` (весь репозиторий, `-race`) — зелёный. Покрытие: `coverage-r2.txt` (74 из 834 строк, все — защитные ветки или код, требующий сервера с тенантом). Diff: `diff-r1.patch`. Ревью Lead: `review-r1-lead.md`. Ревью Neon: `neon-review-1.json`, вердикт rework (по просьбе пользователя «Попроси Neon провести ревью твоих изменений по срезу 030»). Блокер N1 и N2 Lead подтвердил пробами: отбор и сортировка по сумме без `currency:read` давали 200; скрытые FLS суммы оставляли строки. Все 13 замечаний приняты и исправлены. Gates после доработки: `gates-r3.log`.

## Матрица критериев
Все 15 критериев доказаны тестами — таблица в `review-r1-lead.md`.

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| 1 | lead (e2e) | major | executor_error | `frontend/hooks/useReportPage.ts` | Номер документа без ID ссылки; группировка только по `__name` | исправлено |
| 2 | lead | major | executor_error | `frontend/lib/report-ref.ts` | Адрес документа мимо `buildEntityUrlByRoute` | исправлено |
| 3 | lead | minor | executor_error | `compiler/register.go` | `as_of_date` с наносекундами | исправлено |
| 4 | lead | minor | executor_error | `frontend/lib/report-grouping.ts` | Окончания строк | исправлено |
| 5 | gates | major | executor_error | `configurations/trade/content/*_integration_test.go` | Фикстуры без права регистра | исправлено |
| 6 | gates | minor | executor_error | `pkg/sdk/sdk_test.go` | Пример версии | исправлено |
| 7 | lead | minor | executor_error | `readpolicy/report.go` | Отказы во время выполнения не покрыты | исправлено |
| 8 | lead (N7) | major | executor_error | `configurations/trade/content/register_reports_integration_test.go` | Фикстура проводила заказ без записи документа, поэтому номер был пуст | исправлено: заказ записан и проведён своими маршрутами |

### Ревью Neon

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | neon | blocker | executor_error | `internal/infrastructure/readpolicy/register.go:95-114` | Обход права catalog:currency:read, RLS/CEL и FLS справочника валют, а также сложение сумм в разных валютах при использовании денежного ресур | исправлено: Access суммы требует права и полей валюты; валюта группируется и соединяется с её RLS и правилами; запасной HAVING — по валютам, DISTINCT по выбранным колонкам; TestRegisterAmountsKeepTheirCurrency |
| N2 | neon | major | executor_error | `internal/infrastructure/readpolicy/register.go:198-207` | Если FLS скрывает все ресурсы регистра (например, -amount в customer_settlements или -quantity и -amount в debts) и запрос выбирает только и | исправлено: HAVING FALSE, если читателю не виден ни один ресурс; тест в TestRegisterAmountsKeepTheirCurrency |
| N3 | neon | major | executor_error | `internal/infrastructure/http/v1/handlers/dataset_handler.go:104-105` | HandleExport (dataset_handler.go:105), HandleGrouped (dataset_handler.go:163) и ReportGenerator.buildReportMeta (internal/infrastructure/aut | исправлено: export, grouped и регламентная отправка берут ReadableMeta; поле без Access не предлагается (fail-closed) |
| N4 | neon | major | executor_error | `internal/infrastructure/http/v1/register_metadata.go:20-26` | Проверка коллизии ключа декларативного регистра с маршрутным регистром (register_metadata.go:23) сравнивает strings.ReplaceAll(route.RoutePr | исправлено: KeyedRegisterRoute.RegisterKey, exchange-rates называет exchange_rate; тесты коллизии |
| N5 | neon | major | executor_error | `internal/infrastructure/reporting/export/export.go:97-99` | После N2 compiler.Execute возвращает TypeQuantity строкой ("1.25"), но export.XLSX (export.go:97-99) передаёт row.Item[col.Key] в excelize.C | исправлено: количество в XLSX — числовая ячейка через ExcelDecimal; TestQuantityIsANumberCell |
| N6 | neon | major | executor_error | `frontend/hooks/useReportPage.ts:854-859` | При самопроверке r1 клиентская группировка в displayRows (useReportPage.ts:833) была исправлена на поиск базовой колонки через c.type === "r | исправлено: общий groupColumnKey для экрана и выгрузки; unit и e2e проверяют exportGroupBy |
| N7 | neon | major | executor_error | `configurations/trade/content/register_reports_integration_test.go:28-92` | TestTradeRegisterReports не доказывает ключевые части критерия 14 (spec.md:188, принято по N12): (1) вместо HTTP-роутера NewRouter вызывает  | исправлено: TestTradeRegisterReports через обработчики сервера (sdktest.ReportRoutes): metadata, пустой Select, grouped, xlsx, 1.25, номер заказа, начальный остаток, долг на дату, RLS, FLS; заказ записан и проведён своими маршрутами |
| N8 | neon | major | executor_error | `internal/infrastructure/automation/reporting/register_integration_test.go:22-63` | TestScheduledRegisterReport проверяет только период расписания (PeriodLastMonth и PeriodAsOfNow), но вообще не проверяет обязательную часть  | исправлено: исполнитель с профилем «организация A»; ожидания пересчитаны без организации B |
| N9 | neon | major | executor_error | `internal/infrastructure/http/v1/register_access_integration_test.go:76-143` | TestDocumentMovementsRegisterAccess не проверяет три обязательных состояния из критерия 13 (spec.md:187, принято по N7): (1) FLS скрывает RL | исправлено: скрытое FLS измерение RLS проверяется по хранимому значению; регистр сведений под правом документа; администратор видит всё |
| N10 | neon | minor | executor_error | `internal/infrastructure/reporting/compiler/register.go:75-95` | Два краевых дефекта в compiler/register.go: (1) В registerPeriod (строки 75-95) переменная end запоминается до to = t.AddDate(0, 0, 1). При  | исправлено: момент from и дата to в тот же день допустимы; пустой список отбора не добавляет колонку; тесты |
| N11 | neon | minor | executor_error | `internal/application/readaccess/service.go:127-142` | Запрет чтения регистра по ID стоит только в authorizedReadAdapter.Read (authorized_read.go:85), поэтому при пустом списке IDs (service.go:14 | исправлено: requireRows отклоняет регистр в ReadIDs и Search; тест |
| N12 | neon | minor | executor_error | `internal/infrastructure/reporting/compiler/discovery.go:87-89` | В fieldToTreeNode (discovery.go:87-89) поля RefCategory и RefPresentation заполняются только при prefix == "". Для вложенных ссылок на докум | исправлено: категория и представление ссылки на любой глубине; TestNestedReferencesKnowTheirTarget |
| N13 | neon | nit | executor_error | `docs/systems/reporting-system.md:91,105` | В reporting-system.md:91,105 отмечено, что без as_of_date остатки читаются из таблицы остатков и период не ограничен, но не сказано прямо (к | исправлено: документ описывает остатки с будущими движениями без as_of_date |

Записано без доработки: количество показывается через `Number` (последний знак теряется выше ~9·10¹¹); `sales` и `stock` без организации — в плане «Торговли».

## Итог
Доработано: 13 замечаний Neon (1 blocker, 8 major, 3 minor, 1 nit). Записано без доработки: 2. Дальше — ревью Astra, цикл 2 (решение пользователя: «отдавай результат на ревью Astra 6.3 … Neon пока не используй»).
