Ты — архитектор ERP в регламенте «Консенсус двух архитекторов». Проведи ревью реализации среза 030 «Регистры накопления как источник отчётов». Ты согласовал его спецификацию в раунде проектирования (`neon-design-1.json`, ответы Lead — `design-discussion.md`).

Исполнитель этого среза — Lead, а не Sol, поэтому отчёта Sol нет. Матрицу «критерий → тест» и самопроверку Lead найдёшь в `review-r1-lead.md`. Это материал для проверки, а не истина. Свою оценку сделай независимо: открой каждый тест и проверь, что он доказывает критерий во всех состояниях.

Материал (пути от корня репозитория, каталог задачи `.agents/consensus/tasks/030-register-report-sources/`):
- спецификация: `spec.md`, обсуждение: `design-discussion.md`, твой вердикт проектирования: `neon-design-1.json`;
- полный дифф от `HEAD`, включая новые файлы: `diff-r1.patch`;
- непокрытые изменённые строки: `coverage-r2.txt`;
- журналы проверок: `gates-r1.log` (красный), `gates-r2.log` (зелёный);
- самопроверка Lead: `review-r1-lead.md`.

Главное в коде:
- построение SQL вида: `internal/infrastructure/readpolicy/register.go`, `report.go`;
- запрос и период: `internal/infrastructure/reporting/compiler/register.go`, `register_bind.go`, `compiler.go` (ветка регистра в `BuildQuery`, `normalizeQuantity`), `meta_builder.go` (`ReadableMeta`);
- поля и виды: `internal/domain/reports/registerreport/registerreport.go`, `internal/domain/reports/schema/register_view.go`;
- метаданные и права: `internal/infrastructure/reporting/registermeta/registermeta.go`, `internal/infrastructure/http/v1/register_metadata.go`, `permissions.go`, `read_metadata.go`, `routes_documents.go`;
- вкладка «Движения»: `internal/application/readaccess/movements.go`, `internal/domain/registers/accumulation/register.go` (`ReadableDocumentMovements`);
- исключение из ссылок: `internal/infrastructure/storage/postgres/{ref_resolver_repo.go,typed_guard.go,authorized_read.go}`;
- «Торговля»: `configurations/trade/content/report_datasets.go`, регистры `configurations/trade/domain/registers/*/movement.go`;
- фронтенд: `frontend/hooks/useReportPage.ts`, `frontend/lib/report-ref.ts`, `frontend/components/shared/report-page.tsx`, `frontend/components/settings/security-profile/*`, `frontend/configuration/trade/lib/navigation.ts`;
- тесты: `*register*_test.go` в `reporting/compiler`, `http/v1`, `automation/reporting`, `domain/registers/accumulation`, `domain/reports/registerreport`; `configurations/trade/content/register_reports_integration_test.go`; `frontend/tests/trade-register-reports.spec.ts`, `frontend/tests/unit/report-ref.spec.ts`.

Проверь по схеме review-verdict:
- **Права.** Есть ли обход права регистра, RLS, CEL или прав на поля:
  - через выбор, отбор, группировку, сортировку, выгрузку и параметры;
  - через свёртку невыбранных измерений и `HAVING` по невыбранным суммам;
  - через таблицу остатков вместо движений;
  - через присоединение валюты;
  - через представление регистратора;
  - через плановую отправку;
  - через вкладку «Движения»;
  - через метаданные отчёта.
- **Корректность формул и периода:**
  - начальный и конечный остаток, приход, расход, оборот;
  - сутки в поясе тенанта, моменты, `as_of_date`, округление до микросекунд;
  - нулевые строки.
- **Выполнение решений проектирования.** Выполнено ли каждое принятое возражение N1–N13 из `design-discussion.md`?
- **Слои и границы:**
  - правила `internal/architecture`;
  - только `pkg/sdk` в конфигурации;
  - фасад SDK без своих типов;
  - версия SDK 6.2.0 и журнал изменений.
- **Тесты.** Доказывает ли каждый тест свой критерий? Чего не хватает?
- **Документация:** `docs/systems/reporting-system.md`, `posting-engine.md`, `auth-security.md`, `docs/sdk/CHANGELOG.md`, `docs/automotive/architecture.md`.

Каждое замечание — с файлом и строкой. То, что ты не можешь проверить запуском, помечай как гипотезу: Lead проверит её опытом. Причину `tooling_gap` ставь, если проблему должны были поймать автоматические проверки, а не исполнитель.
