Ты — архитектор ERP в регламенте «Консенсус двух архитекторов». Проведи ревью реализации среза 030 «Регистры накопления как источник отчётов».

Ты видишь этот срез впервые. Спецификацию согласовывал Neon (`neon-design-1.json`, ответы Lead — `design-discussion.md`). Реализует Lead, а не Sol, поэтому отчёта Sol нет. Пользователь попросил, чтобы второе ревью провела ты.

Порядок работы:
1. Сначала сделай **своё независимое ревью** полного диффа `diff-r2.patch`. Не читай `neon-review-1.json`.
2. Потом прочитай `neon-review-1.json` и раздел Neon в `review-r1.md`. Проверь, что исправление каждого замечания N1–N13 действительно закрывает дыру во всех состояниях, а не только в тесте. Изменения после ревью Neon — в `diff-r2-delta.patch`.

Материал (каталог задачи `.agents/consensus/tasks/030-register-report-sources/`, пути от корня репозитория):
- спецификация: `spec.md`, обсуждение проектирования: `design-discussion.md`;
- полный дифф от `HEAD`, включая новые файлы: `diff-r2.patch`; дельта после ревью Neon: `diff-r2-delta.patch`;
- непокрытые изменённые строки: `coverage-r3.txt`;
- журналы gates: `gates-r1.log` (красный), `gates-r2.log` и `gates-r3.log` (зелёные);
- самопроверка Lead (матрица «критерий → тест»): `review-r1-lead.md`. Это материал для проверки, а не истина.

Главное в коде:
- SQL видов регистра: `internal/infrastructure/readpolicy/register.go` (`buildRegisterView`, `planRegisterResources`), `report.go`;
- запрос и период: `internal/infrastructure/reporting/compiler/register.go`, `register_bind.go`, `compiler.go`, `meta_builder.go` (`ReadableMeta`), `discovery.go`;
- поля, права полей, виды: `internal/domain/reports/registerreport/registerreport.go`, `internal/domain/reports/schema/register_view.go`;
- метаданные, права, маршруты: `internal/infrastructure/reporting/registermeta/registermeta.go`, `internal/infrastructure/http/v1/register_metadata.go`, `permissions.go`, `routes_documents.go` (`MountReportRoutes`), `handlers/dataset_handler.go`, `internal/platformcontent/exchange_rates.go`;
- выгрузка: `internal/infrastructure/reporting/export/export.go`; регламентная отправка: `internal/infrastructure/automation/reporting/generator.go`;
- сервис чтения и вкладка «Движения»: `internal/application/readaccess/service.go`, `movements.go`, `internal/domain/registers/accumulation/register.go`;
- «Торговля»: `configurations/trade/content/report_datasets.go`, регистры `configurations/trade/domain/registers/*/movement.go`;
- SDK: `pkg/sdk/reports/registerreport`, `pkg/sdk/sdktest/router.go`, `docs/sdk/CHANGELOG.md`;
- фронтенд: `frontend/hooks/useReportPage.ts`, `frontend/lib/report-ref.ts`, `frontend/components/settings/security-profile/*`, `frontend/configuration/trade/lib/navigation.ts`;
- тесты: `*register*_test.go` в `reporting/compiler`, `http/v1`, `automation/reporting`, `domain/registers/accumulation`, `domain/reports/registerreport`; `reporting/export/quantity_test.go`; `reporting/reporttest/registers.go`; `configurations/trade/content/register_reports_integration_test.go`; `frontend/tests/trade-register-reports.spec.ts`, `frontend/tests/unit/report-ref.spec.ts`.

Проверь по схеме review-verdict:
- **Права.** Можно ли обойти право регистра, RLS, CEL-правила или права на поля регистра и валюты? Пути:
  - выбор, отбор (`filters` и `advancedFilters`), группировка, сортировка, выгрузка, параметры периода;
  - свёртка невыбранных измерений, `HAVING` по невыбранным суммам, обёртка `DISTINCT`;
  - таблица остатков вместо движений;
  - присоединение валюты;
  - представление регистратора и ссылок;
  - регламентная отправка от имени исполнителя;
  - вкладка «Движения» документа;
  - метаданные отчёта, `/grouped`, `/export`;
  - `ReadIDs` и `Search` сервиса чтения.
- **Корректность:**
  - формулы начального и конечного остатка, прихода, расхода и оборота;
  - суммы в разных валютах;
  - сутки в поясе тенанта, моменты, `as_of_date`, округление до микросекунд, смешанные границы;
  - нулевые строки.
- **Решения проектирования.** Выполнено ли каждое принятое возражение из `design-discussion.md`?
- **Слои и границы:**
  - правила `internal/architecture`;
  - только `pkg/sdk` в конфигурации;
  - фасад SDK без своих типов;
  - версия SDK 6.2.0 и журнал изменений.
- **Тесты.** Доказывает ли каждый тест свой критерий во всех состояниях? Чего не хватает?
- **Документация:** `docs/systems/reporting-system.md`, `posting-engine.md`, `auth-security.md`, `docs/sdk/CHANGELOG.md`, `docs/automotive/architecture.md`.

Каждое замечание — с файлом и строкой. Ты работаешь только на чтение и не можешь запускать тесты. То, что не проверить чтением кода, помечай как гипотезу: Lead проверит её опытом. Причину `tooling_gap` ставь, если проблему должны были поймать автоматические проверки, а не исполнитель.
