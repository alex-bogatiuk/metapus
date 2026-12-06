# 013 — обсуждение проектирования

## Раунд 1 (Neon, `neon-design-1.json`, verdict: agree_with_changes)

| # | Тяжесть | Суть | Решение Lead |
|---|---|---|---|
| N1 | blocker | Явная схема 2 у ожидаемого TRON internal_value без доказательства → сравнение хеша без трассы → `ErrVerificationMismatch` → hold сети | **Принято.** Проверил: `processor.go:913-918` ставит hold на mismatch; сейчас путь вечно ждёт на `ErrDecoderVersionConflict`. `ExpectedAccountingTransfer` берёт трассу из inbox-payload через `RebuildBlockchainEvent`; нет строки/трассы — ошибка чтения (ожидание без hold). Критерий 7 |
| N2 | blocker | `LEFT JOIN … FOR SHARE` недопустим; `FOR SHARE` на сети — новая блокировка в обратном порядке; не заданы ton/solana и несуществующая сеть | **Принято** целиком: первый запрос без изменений, в ветке `ErrNoRows` обычный `SELECT chain_family`; evm → 1, tron → конфликт, прочие → `ErrUnsupportedEvidenceFamily`, нет сети → ошибка. Критерий 6 |
| N3 | major | Пропущены производители: `expectedInboxTransfer`, fallback `RebuildBlockchainEvent`, `pollConfirmations` без verifier, `receipttest` источники; неверная ссылка `record.go:236` | **Принято.** Все в «Что входит» §2/§4; fallback `RebuildBlockchainEvent` удалён; grep расширен на `VerificationSource{` |
| N4 | major | Форма допускает (1, internal_value); нетипизированная ошибка версии в `Validate` | **Принято.** Пара запрещена `ErrDecoderVersionConflict`; `Validate` возвращает сентинел. Критерии 2, 3 |
| N5 | major | Верификаторы и чтение JSONB обходят проверку; `RouteExpectedTransfer` молча false | **Принято.** Вход `verifyTransfer` обоих верификаторов, разбор в `chain_observation.go`, `worker_status.go`, `RebuildBlockchainEvent`; `RouteExpectedTransfer` → `ErrInvalidEventKind`. Shadow `ComparisonSources` не проверяются. Критерии 8, 9, 10 |
| N6 | major (tooling_gap) | Узкий фильтр integration пропускает ломающиеся AML/accounting фикстуры | **Принято.** `integration` — все пакеты крипто с интеграционными тестами; фикстуры `amlRoutingFixture`, `accountingProof` названы в §7 |
| N7 | major | Вакуумные/неполные критерии #3–#8 | **Принято.** Матрица переписана: `require.Len(events,1)`, TRON без строки со схемой 1, ton, absence proof, NetworkFeeProof, атомарность блока, shadow-успех, `payload->>` |
| N8 | minor | В json/v2 `omitempty` не скрывает int 0 | **Принято, проверено опытом:** `json.Marshal(VerificationSource{})` и `BlockchainEvent{}` через `pkg/sdk/json` дают `"decoderVersion":0`. `VerificationSource` → `omitzero`; текст о wire-байтах исправлен |
| N9 | minor | Нет CHECK на `reg_crypto_chain_observations.event_kind`; DEFAULT 'native_value' | **Принято частично:** CHECK добавлен во владеющую миграцию; отказ от DEFAULT 'native_value' и `payload DEFAULT '{}'` — отдельный срез (все INSERT и фикстуры), записан в «Что не входит» |
| N10 | minor | Аргументация *LegacyV1 без vault-плагинов; json-contracts.md; iTRX в платформе; COALESCE для всех семейств | **Принято:** всё в «Решения», «Документация», §8 и «Что не входит» |

Несогласованных blocker/major нет — раунд 2 не нужен. Статус spec → agreed.
