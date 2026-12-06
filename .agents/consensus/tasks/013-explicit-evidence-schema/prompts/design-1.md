# Задача 013, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/013-explicit-evidence-schema/spec.md`. Задача — сделать схему доказательства (`BlockchainEvent.DecoderVersion`) и вид события (`EventKind`) в крипто обязательными у каждого производителя и убрать угадывание: `EffectiveEvidenceSchema` (0 → схема 1), `EffectiveEventKind` (пустой вид → по `TokenContract`), fallback версии источника доказательства (0 → 1) и «нет строки ingestion → схема 1» в `saveVerification`. Кодеки JSON v1 в `pkg/sdk/json` остаются (решение в спеке).

Контекст. Стадия MVP: клиентов и production-данных нет, слоёв совместимости не делаем (`.agents/rules/GLOBAL.md` §0).

Прочитай:
- `docs/reference/crypto-canonical-contracts.md`;
- `internal/configuration/crypto/domain/crypto/block_ingestion.go` (`TransferEvidenceSchemaFor`, `EffectiveEvidenceSchema`, `VerificationSource`, `TransferVerification.Validate`, `EconomicsHash`), `blockchain_event.go` (`BlockchainEvent`, `EffectiveEventKind`), `accounting_effect.go` (`ValidateEvent`), `transfer_evidence_test.go`;
- `internal/configuration/crypto/infrastructure/blockchain/evm/watcher.go` (сборка событий ≈:334 и ≈:465), `evm/transfer_verifier.go`, `evm/network_fee_verifier.go` (источники без версии), `evm/funding/record.go`;
- `internal/configuration/crypto/infrastructure/blockchain/tron/transfer_verifier.go` (≈:59), `tron/block_rpc.go` (≈:319), `tron/receipt_normalizer_test.go` (`TestCanonicalTransferEvidenceGolden`);
- `internal/configuration/crypto/infrastructure/storage/postgres/crypto_repo/block_ingestion.go` (`CaptureBlock`, `saveVerification`, `ExpectedAccountingTransfer`), `chain_observation.go` (`capture`), `native_funding_evidence.go`, `block_ingestion_integration_test.go`;
- `internal/configuration/crypto/infrastructure/crypto_worker/chain_observation.go`, `processor.go` (`Process`);
- `internal/architecture/dependencies_test.go` (`TestEncodingJSONV1IsIsolatedToCompatibilityFacades`), `pkg/sdk/json/json.go`, `internal/configuration/crypto/domain/crypto/chain.go` (≈:320), `internal/configuration/crypto/infrastructure/crypto/resources/itrx/client.go` (≈:293);
- DDL: `db/configuration/crypto/00001_crypto_core.sql` (`sys_crypto_block_ingestion.decoder_version`, столбцы `event_kind`).

Оцени:
1. Полноту списка производителей событий: есть ли путь, где production-код собирает `BlockchainEvent` без версии или вида и после среза он упадёт на новой проверке (восстановление из строк БД, receipt intake, sweep/treasury/withdrawal recognition, AML routing, external outflow, funding CLI). Где проверку ставить не нужно, а где версию надо дописать.
2. Места проверки формы (`ValidateEvidenceForm`): захват наблюдения, захват блока, `TransferVerification.Validate`. Достаточно ли их; не отклонит ли проверка законное событие (shadow, reorg/orphan, internal_value TRON).
3. `saveVerification`: верно ли выводить ожидаемую версию EVM-сети из семейства при отсутствии строки ingestion и оставлять конфликт для TRON; нужен ли `FOR SHARE` на строке сети.
4. Снятие `omitempty` с `BlockchainEvent.DecoderVersion` и сохранение его у `VerificationSource`: не ломает ли это дедупликацию наблюдений, `EconomicsHash`, golden-векторы TRON, байты доказательств EVM, которые уже где-то сравниваются (например, `evidenceHash`, AML `request_payload`, SQL `00003_crypto_aml.sql:240`).
5. Решение оставить кодеки `*LegacyV1` в платформенном фасаде без переименования.
6. Критерии приёмки: докажут ли тесты утверждения, не пропущены ли состояния (shadow, оба пути watcher, TRON без строки ingestion, доказательство с источниками разных версий).

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, ….
