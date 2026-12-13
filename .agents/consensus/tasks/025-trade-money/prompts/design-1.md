# Проектирование, раунд 1: задача 025 «Деньги: кассы, банковские счета и оплаты по договорам»

Оцени черновик спецификации `.agents/consensus/tasks/025-trade-money/spec.md` как архитектор ERP-систем: домен (как это решено в 1С:УНФ, 1С:ERP, ERPNext, Odoo, что ломается на внедрении у магазина и автосервиса), корректность, полнота раздела «Сквозные механизмы платформы», проверяемость критериев приёмки.

Что прочитать:
- Предыдущий срез расчётов: `.agents/consensus/tasks/004-trade-settlements/spec.md` (особенно «Решения»: форма регистров расчётов постоянна, открытые позиции — отдельным регистром).
- Документация: `docs/trade/README.md` (раздел «Взаиморасчёты»), `docs/systems/subordinate-catalogs.md`, `docs/systems/posting-engine.md` (контроль отрицательных остатков), `docs/systems/transactions.md`, `docs/systems/auth-security.md` (RLS, FLS), `docs/systems/data-import.md`, `docs/systems/marked-deletion.md`.
- Код: `configurations/trade/domain/settlement_parties/parties.go`, `configurations/trade/domain/documents/goods_receipt/model.go`, `configurations/trade/domain/documents/goods_issue/model.go`, `configurations/trade/domain/registers/customer_settlements/`, `configurations/trade/content/register.go`, `configurations/trade/content/settlement_parties.go`, `configurations/trade/content/configuration.go`, `configurations/trade/infrastructure/storage/postgres/settlement_parties_repo/`, `db/configuration/trade/`.
- Архитектурные правила: `.claude/skills/metapus-architecture/` нет в репозитории — опирайся на `docs/systems/configuration-layers.md` и `docs/sdk/README.md`.

Особенно проверь:
1. Состав и границу среза: справедливо ли отложить расшифровку платежа по документам, ввод оплаты на основании и перемещение денег между кассой и счётом в срез 026 и дальше; не делает ли это срез бесполезным для магазина.
2. Решения «четыре документа», «два справочника, подчинённых организации», «два регистра денег», «валюта кассы неизменна», «деньги не уходят в минус».
3. Знаки движений в таблице пункта 6 для возвратов.
4. Организация и валюта из кассы или счёта при создании и изменении; порядок блокировок; проверку черновика при проведении.
5. Не пропущен ли сквозной механизм или состояние в критериях приёмки.

Ответ — JSON по схеме: verdict и список возражений с важностью (blocker, major, minor, nit), у каждого — что не так, почему, что предлагаешь.
