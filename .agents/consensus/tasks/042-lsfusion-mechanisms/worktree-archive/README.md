# Незакоммиченная реализация плана, снятая с рабочего дерева

Снято 2026-12-21 поверх `4a3d4dc2`. Это первая реализация `platform-master/implementation_plan.md`, сделанная до ревью. Срезы, которые ревью приняло (A–G), переделаны и закоммичены отдельно. Всё остальное снято с рабочего дерева сюда: ревью решило это убрать, вернуть на проектирование или сделать заново.

- `tracked.patch` — правки отслеживаемых файлов, относительно `4a3d4dc2`: `git apply --check` проверяет, ложится ли он.
- `untracked.tar` — новые файлы (`tar xf` из корня репозитория).
- `files.json` — оба списка и что осталось в рабочем дереве (`kept`: skills, записи консенсуса, документ о режиме движений).

**Не накладывать целиком.** Часть файлов патча — старые версии того, что позже закоммичено переделанным: например, `routes_system.go` и `router.go` без монитора процессов шага D, генерированные контракты. Брать нужное по файлам и сверять с `HEAD`.

## Что к какому пункту относится

| Пункт | Решение ревью | Файлы |
|---|---|---|
| 1.1 повтор транзакций | убрать до первого потребителя | `postgres/tx_manager*.go`, `IsRetryableConflict` в `postgres/lock_timeout.go` |
| 1.4 профилировщик | убрать до учёта Batch, COPY и нескольких экземпляров | `domain/diagnostics/profiler.go`, `infrastructure/profiler/`, `postgres/profiler_tracer.go`, `json_codec.go`, `handlers/profiler*.go`, `middleware/profiler.go`, маршруты в `router.go` и `routes_system.go`, контракты в `http/contracts/system.go`; фронтенд: `useProfiler.ts`, `profiler-tab.tsx`, `admin/maintenance/page.tsx`, `lib/api/system.ts`, `lib/navigation.ts` |
| 2.3 `batch_write` и `refFilter` | убрать до первого потребителя | `core/security/field_policy*.go`, `field_context.go`, `domain/security_profile/field_policy.go`; `metadata/ref_filter*.go`, `inspector.go`, `registry.go`; фронтенд: `lib/ref-filter.ts`, `auto-form.tsx`, `table-part-editor.tsx`, `processings/[key]/page.tsx` |
| 2.2 шаблоны печати | шаг H: сделать заново с защитой вывода и формой «Торговли» | `db/migrations/00012_print_templates.sql`, `version.go`, `eventlog/types.go`, `domain/printing/`, `infrastructure/printing/`, `postgres/print_template_repo.go`, `dto/` и `handlers/print_templates.go`, `handlers/print.go`, `routes_documents.go`, маршруты в `routes_system.go`; фронтенд: `admin/print-templates/`, `usePrintTemplates.ts`, `admin/page.tsx`, `entity-icon.ts`, `tab-utils.ts` |
| 4.1 платежи на основании | в задачу 027 | `*/basis.go` денежных документов, `payments/basis.go`, `payments/*.go`, `Basis` в моделях денежных документов, `00006_trade_money.sql`, основания в `content/money.go` |
| 4.2 FIFO и доп. расходы | на проектирование: метод — учётная политика, поздние расходы, организация в партиях | `month_closing/fifo*.go`, `CostingMethod` в `month_closing/model.go`, `inventory_cost/method.go`, `registers/inventory_batches/`, `documents/additional_expense/`, `costing_repo/`, `expense_repo/`, `00005_trade_cost.sql`, `00007_trade_landed_cost.sql`, вес и объём в `item/model.go` и `00001_trade_catalogs.sql`, `BatchReceiptID` в `purchases/movement.go`, `goods_receipt/model.go` |
| 4.3 зачёт, сроки, платёжный календарь | в задачу 027 | `documents/debt_offset/`, `registers/payment_schedule/`, `00008_trade_payment_schedule.sql`, `DueDate` в заказе и накладной (`00002`, `00003`), `domain/treasury/`, `treasury_repo/`, `tradehttp/treasury.go`, `usePaymentCalendar.ts`, `payment-calendar/` |
| 3.3 денежные KPI | после 027 | `treasury_repo`, `postgres.CurrencyUnits` (`currency_lookup.go`, `pkg/sdk/postgres`), отчёты денег и себестоимости в `content/report_datasets.go`, `frontend/configuration/trade/lib/api/trade.ts` |
| 4.4 ИИ-импорт | в отдельную задачу | `domain/integrations/document_ai.go`, `providers.go`, `pkg/sdk/integrations/`, `infrastructure/integrations/docai/`, `receipt_ai_import/`, `ai_import_repo/`, `tradehttp/ai_import.go`, `useReceiptAIImport.ts`, `receipt-ai-import/`, провайдер в крипто (`cryptointegrations/catalog.go`, `00001_crypto_core.sql`) |

`content/configuration.go`, `content/register.go`, `docs/sdk/CHANGELOG.md`, навигация и генерированные контракты смешивают несколько пунктов.
