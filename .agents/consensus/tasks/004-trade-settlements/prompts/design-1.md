# Задача 004, проектирование, раунд 1

Оцени черновик спецификации среза: `.agents/consensus/tasks/004-trade-settlements/spec.md` — взаиморасчёты с контрагентами в базе «Торговля и сервис» (`trade`) и удаление старого регистра взаиморасчётов из платформы.

Решение владельца, которое не обсуждается: старый регистр взаиморасчётов, написанный вручную, не остаётся рядом с новым — он переводится на декларативное описание. Обсуждать можно, где должен жить декларативный регистр (платформа или база) и как именно его объявить.

Прочитай перед ответом:
- регламент и критерии: `.agents/consensus/protocol.md` (этап 1), шаблон `.agents/consensus/templates/spec.md`;
- план и контекст: `docs/automotive/architecture.md` (§3, §7, §8.2 «Плательщик — в базе trade»), `docs/trade/README.md`, `docs/systems/configuration-layers.md`;
- спецификацию предыдущего среза как образец уровня детализации: `.agents/consensus/tasks/003-addon-own-parts/spec.md`;
- старый регистр: `internal/domain/registers/settlement/`, `internal/infrastructure/storage/postgres/register_repo/settlement.go`, `internal/core/entity/register.go`, `internal/domain/posting/{engine,visitor,recorder}.go`, `internal/infrastructure/http/v1/routes_documents.go`, `db/migrations/00004_settlement.sql`, `db/migrations/README.md`;
- декларативные регистры: `pkg/sdk/registers/accumulation/`, `internal/domain/registers/accumulation/`, регистры `configurations/trade/domain/registers/` (особенно `stock`, `purchases`, `sales`), их миграции `db/configuration/trade/`;
- документы `trade`: `configurations/trade/domain/documents/{customer_order,goods_issue,goods_receipt}/` (модели и `basis.go`), регистрация `configurations/trade/content/register.go`, сид `configurations/trade/content/seed.go`, тесты `configurations/trade/content/*_integration_test.go`;
- справочники платформы: `internal/domain/catalogs/contract/`, `internal/domain/catalogs/organization/`, `db/migrations/00003_catalogs.sql`;
- документы механизмов из раздела «Сквозные механизмы платформы»: `docs/systems/posting-engine.md`, `filtering.md`, `marked-deletion.md`, `related-documents.md`, `auth-security.md`, `reporting-system.md`, `transactions.md`; `docs/sdk/README.md`.

Что проверить в первую очередь:
1. Верны ли утверждения черновика о коде: что старый регистр не пишет ни один документ; что `pkg/sdk` его выставляет или нет; какие тесты и документы на него опираются; что декларативные регистры дают перепроведение, отмену, вывод движений и источник отчётов. Неверное утверждение — `blocker` или `major` с `file:line`.
2. Раздел «Сквозные механизмы платформы»: нет ли механизма, который срез задевает, а черновик пропустил или описал неверно.
3. Модель расчётов по существу домена: измерения (организация, контрагент-плательщик, договор, валюта), знак остатка, два регистра вместо одного, отказ пока от измерений «документ расчётов» и «заказ» и от суммы в валюте учёта. Как это сделано в 1С:УНФ и 1С:ERP (РН «Расчёты с покупателями/поставщиками»), SAP (AR/AP subledger, sold-to и payer), ERPNext (Payment Ledger Entry, party/party_type, against_voucher) и что ломается на внедрении, если сейчас выбрать иначе. Особенно: не придётся ли менять форму регистров, когда придут оплаты и авансы под заказ.
4. Организация в документах и её подстановка по умолчанию, проверка договора в хуке — правильно ли разделены `Validate` и хук, нет ли гонки или обхода (запись через ввод на основании, импорт, API без поля).
5. Нарезка: можно ли закоммитить срез целиком и проходит ли он `make check`, или его надо резать (например, удаление старого регистра отдельно).
6. Критерии приёмки: каждый ли проверяем и доказывает ли названный тест критерий целиком.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, … — номера сохраняются в следующих раундах.
