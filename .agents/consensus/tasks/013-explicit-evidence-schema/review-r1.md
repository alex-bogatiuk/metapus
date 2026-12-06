# 013 — ревью, цикл 1 (сводное)

Gates r1: зелёные (unit, lint, contracts, integration — все пакеты крипто). Покрытие: 13 из 170 изменённых строк без покрытия — только ветки ошибок.
Neon: `approve`, blocker/major нет. Lead: blocker/major нет.

| # | Автор | Тяжесть | Суть | Решение |
|---|---|---|---|---|
| N1 | neon | minor | `ListFinalAMLInternalTransfers` без теста (строки 67-70) | Принято как замечание, без доработки: ветка ошибки, проверка формы покрыта в соседних точках чтения |
| N2 | neon | minor | `ExpectedAccountingTransfer` без `ValidateEvidenceForm` после вывода схемы и без сверки inbox-события | Принято как замечание, без доработки: вход верификаторов проверяет форму; при правке файла — добавить |
| N3 = L1 | neon, lead | pre_existing | Hold `chain_observation_needs_review` нарушает CHECK `reg_crypto_network_holds.reason` — эскалация на 8-й попытке откатывается | Отдельная задача (предложена пользователю) |
| N4 | neon | minor | `TestProcessorNetworkCatalogLoadsEveryAsset` создаёт 8 БД | Не исправляется в срезе (7 с на прогон) |
| N5 | neon | minor (tooling_gap) | gates не запускают миграционный тест при правке `db/**` | Проверено Lead: `TestRunAllFreshCryptoLifecycleSchema` — ok. Инструмент gates — кандидат на доработку |
| N6 | neon | nit | Вывод команд в отчёте Sol; пустая строка в импортах теста | Перепроверено Neon и Lead — чисто |
| L2 | lead | nit | `expectedInboxTransfer` берёт блок из payload (актуальнее колонок) | Корректно |
| L3 | lead | nit | «iTRX HMAC body» в справочнике json-contracts.md | Оставлено |

Принятых blocker/major нет → приёмка.
