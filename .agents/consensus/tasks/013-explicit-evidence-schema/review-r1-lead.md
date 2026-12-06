# 013 — ревью Lead, цикл 1

Прочитал целиком: `domain/crypto/block_ingestion.go`, `blockchain_event.go`, `wallet_allocation.go`, `accounting_effect.go`; `crypto_repo/block_ingestion.go` (`CaptureBlock`, `saveVerification`, `ExpectedAccountingTransfer`), `chain_observation.go`, `expected_transfer.go`, `worker_status.go`; оба `transfer_verifier.go`; `crypto_worker/processor.go` (`pollConfirmations`), `receipt_intake.go`, `chain_observation.go`; DDL, документы, комментарии платформы. Критерии 1–13 сопоставлены с тестами отчёта, имена найдены (новые файлы `evidence_schema*_test.go`).

| # | Тяжесть | Место | Замечание |
|---|---|---|---|
| L1 | pre_existing | `crypto_worker/chain_observation.go:159`, `db/configuration/crypto/00001_crypto_core.sql:1756` | Эскалация наблюдения пишет hold с `reason = 'chain_observation_needs_review'`, а CHECK `reg_crypto_network_holds.reason` его не допускает: на 8-й попытке вставка падает, наблюдение не эскалируется. Найдено Sol, проверено по DDL. Вне среза — отдельная задача |
| L2 | nit | `expectedInboxTransfer` | Теперь блок и хеш берутся из payload, а не из колонок строки. Upsert inbox обновляет `payload`, но не `block_number/block_hash` (`chain_event_inbox.go:62-67`) — payload актуальнее; поведение корректно, отмечаю как смену источника |
| L3 | nit | `docs/reference/json-contracts.md:41` | Строка таблицы по-прежнему называется «iTRX HMAC body» — справочник документации, не код платформы; оставить |

Blocker/major от Lead: нет.
