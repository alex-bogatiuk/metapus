## Сделано

- `BlockchainEvent` требует явные `DecoderVersion` и `EventKind`. Доменная проверка применяется при захвате, в верификаторах, при проверке доказательств и чтении JSONB. [block_ingestion.go](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/configuration/crypto/domain/crypto/block_ingestion.go:54)
- `ExpectedAccountingTransfer` восстанавливает трассу TRON `internal_value` из inbox при отсутствии доказательства. Нет строки или идентичности трассы — опрос получает ошибку чтения и откладывает проверку. Семейство сети при сохранении доказательства читается обычным `SELECT` только при отсутствии строки ingestion. [block_ingestion.go](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/configuration/crypto/infrastructure/storage/postgres/crypto_repo/block_ingestion.go:194)
- Добавил `CHECK` на вид наблюдения во владеющей миграции. Обновил фикстуры AML, accounting и inbox, платформенные комментарии JSON и описание действующих byte-контрактов. [00001_crypto_core.sql](/Users/alexandrbogatiuk/GolandProjects/metapus/db/configuration/crypto/00001_crypto_core.sql:1994), [crypto-canonical-contracts.md](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/reference/crypto-canonical-contracts.md:27), [json-contracts.md](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/reference/json-contracts.md:40)

### Проверенные точки создания событий и источников

| Место | Решение |
|---|---|
| `evm/watcher.go` | Нативный перевод и лог ERC-20 явно получают схему 1 |
| `evm/funding/record.go` | Событие для верификатора получает схему 1. Второй литерал создаёт `ConfirmedTransfer`, у которого своё представление |
| `evm/transfer_verifier.go` | Источники доказательства уже получают схему 1 |
| `evm/network_fee_verifier.go` | Источники комиссии оставляют схему перевода незаданной. JSON опускает поле через `omitzero` |
| `tron/block_decoder.go` | Общий шаблон уже задаёт схему 2, а ветки native, log и internal присваивают явный вид |
| `tron/block_rpc.go` | Источники доказательства уже получают схему 2 |
| `crypto_worker/processor.go` | Подтверждение и reorg без verifier получают схему через `TransferEvidenceSchemaFor` |
| `crypto_worker/receipt_intake.go` | Ожидаемое событие восстанавливается из payload со схемой и трассой. Направление задаётся как `incoming` |
| `crypto_repo/block_ingestion.go` | Ожидаемое событие получает схему и трассу из доказательства либо схему семейства и, для `internal_value`, трассу из inbox |
| `crypto_repo/native_funding_evidence.go` | Уже задаёт `native_value` и вычисляет схему по семейству |
| `crypto_repo/sweep_recognition.go` | Уже задаёт вид по стандарту токена и схему по семейству |
| `crypto_repo/treasury_recognition.go` | Уже задаёт вид по стандарту токена и схему по семейству |
| `crypto_repo/withdrawal_recognition.go` | Уже задаёт вид по стандарту токена и схему по семейству |
| `receipttest/receipttest.go` | Событие уже задаёт схему. Каждый источник теперь получает ту же схему для обоих семейств |
| `domain/crypto/wallet_allocation.go` | Событие восстанавливается из обязательного payload. Пустые `BlockchainEvent{}` служат значениями возврата при ошибках |
| `crypto_repo/custody_loss_recognition.go` | Буфер `Scan` используется для построения `AccountingTransferBasis`. Схема берётся из доказательства при построении ожидаемого события |

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | Статическая проверка · `git grep` и просмотр `RebuildBlockchainEvent` | Старых методов и подстановки схемы 1 при нуле нет. Восстановление требует JSONB payload и накладывает из строки только состояние подтверждения и каноничности |
| 2 | `domain/crypto` · `TestValidateEvidenceFormRequiresSchemaAndKind` | Принимает native и log на схемах 1 и 2 и internal на схеме 2. Схемы 0, 3, −1 и internal на схеме 1 дают `ErrDecoderVersionConflict`. Пустой и неизвестный вид дают `ErrInvalidEventKind` |
| 3 | `domain/crypto` · `TestTransferVerificationRejectsImplicitSchema` | Принимает явные EVM и TRON доказательства и доказательство отсутствия. Отклоняет нулевую схему события, доказательства и второго источника, схему чужого семейства у источника в обе стороны и пустой вид. `NetworkFeeProof` проходит с источниками без версии, а JSON пустого источника опускает поле |
| 4 | `evm` · `TestWatcherCheckpointWaitsForSuccessfulEventProcessing`, `TestTokenWatcherEmitsContractLogWithSchemaV1` | Каждый watcher отдаёт ровно одно событие из подписанной транзакции. Нативный перевод и лог ERC-20 имеют соответствующий вид и схему 1. Оба проходят `ValidateEvidenceForm` |
| 5 | `crypto_repo` · `TestEvidenceSchemaObservationCaptureRejectsImplicitForm` | `Capture` и `CaptureShadow` возвращают нужные сентинелы для нулевой схемы и пустого вида и оставляют ноль строк. Валидный payload содержит `decoderVersion = 1`. Прямой `INSERT` с `other` падает на `CHECK` |
| 6 | `crypto_repo` · `TestEvidenceSchemaVerificationFollowsNetworkFamily` | EVM без ingestion принимает 1 и отклоняет 2. TRON без ingestion отклоняет обе схемы, со строкой принимает 2 и отклоняет 1. TON даёт `ErrUnsupportedEvidenceFamily`, отсутствующая сеть — `pgx.ErrNoRows` |
| 7 | `crypto_repo` · `TestEvidenceSchemaExpectedTransferCarriesFamilySchema` | Без доказательства EVM получает 1, TRON log — 2, TRON internal — 2 и три поля трассы из inbox. Отсутствие строки или трассы даёт ошибку. С `VerificationID` тест различает версию доказательства и схему семейства, а также трассу доказательства и трассу inbox |
| 8 | `evm` · `TestTransferVerifierRejectsImplicitSchema`, `tron` · `TestTRONVerifierRejectsImplicitSchema` | EVM отклоняет 0, 2 и пустой вид до RPC. TRON отклоняет 0 и 1 у native и log, а также пустой вид. Валидный internal с полной трассой проходит проверку блока по двум источникам |
| 9 | `crypto_repo` · `TestTRONBlockCaptureAtomicFenceProofAndTargetRegistration`, `TestTRONShadowStoresAuditWithoutFinancialInboxOrEvidence` | Невалидное второе событие с пустым видом или схемой 1 вне наблюдаемых адресов откатывает записи первого и сохраняет `last_block`. Shadow принимает источники сравнения без версии, отклоняет событие без схемы и сохраняет только аудит |
| 10 | `domain/crypto` · `TestRebuildBlockchainEventRequiresPayload`, `crypto_worker` · `TestChainObservationRejectsImplicitPayload` | `''`, `{}`, `null`, отсутствие `txHash`, схема 0 и пустой вид отклоняются. Полный payload сохраняет схему и трассу, состояние берётся из строки. Наблюдение со схемой 0 не достигает обработчика и получает `last_error` при возврате в `pending` |
| 11 | `crypto_worker` · `TestExpectedInboxTransferKeepsPayloadIdentity`, `TestPollConfirmationsWithoutVerifierEmitsFamilySchema` | Inbox сохраняет схему 2 и все поля трассы, направление становится `incoming`. Опрос без verifier выдаёт схемы 1 и 2 по семейству для подтверждения и reorg |
| 12 | `tron` · `TestCanonicalTransferEvidenceGolden`, `domain/crypto` · `TestTransferEvidenceKeepsOrdinaryEconomicsAndBindsInternalTrace` | Исходные golden-векторы совпадают. Native и log имеют одинаковый `EconomicsHash` на схемах 1 и 2. Хеш internal зависит от `TraceHash`, а смена позиции трассы его сохраняет |
| 13 | Unit-пакеты крипто и все пакеты из `integration` | Оба прогона прошли, включая AML routing и повтор записи accounting evidence с явными версиями |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — код 0. Go выдал предупреждение о записи служебного файла в кэш модулей вне доступной для записи директории.
- `go test -short ./internal/architecture/... ./internal/core/json/... ./pkg/sdk/...` — прошло.
- `go test -short ./internal/configuration/crypto/...` — прошло.
- `golangci-lint run --new-from-rev=HEAD ./internal/configuration/crypto/... ./internal/core/json/... ./pkg/sdk/json/...` — `0 issues`.
- `go run ./cmd/integration-test` с аргументами из `integration` и указанным PostgreSQL — все пакеты прошли с `-race`. [Лог прогона](/private/tmp/metapus-013-gate.log)
- `migration` · `TestRunAllFreshCryptoLifecycleSchema` — `Up → Down → Up` на свежей базе прошёл.
- `git grep -nw 'EffectiveEvidenceSchema\|EffectiveEventKind'` — 0 совпадений, код 1. Поиск подстановки при нулевой версии в `domain/crypto` — 0 совпадений. `git diff --check` прошёл.
- `git grep -nE '\.(Publish|EnqueueOutbox)\('` по рабочему коду крипто — 17 вызовов. Проверил их payload и сборку lifecycle webhook. Outbox передаёт DTO, идентификаторы и данные merchant events без полного `BlockchainEvent`.

## Отступления

- В `custody_loss_recognition.go` буфер `Scan` имеет тип `BlockchainEvent`, хотя спецификация называет `AccountingTransferBasis`. Сохранил существующий путь. Буфер даёт колонки для поиска доказательства и построения basis.
- Полный прогон выявил зависимость между фикстурами разных пакетов через общую БД. Перевёл тесты захвата блока и чтения каталога на существующие изолированные базы. Проверки самих сценариев сохранены.
- Тест чтения повреждённого наблюдения проверяет штатный повтор на первой попытке. На восьмой попытке существующая ветка эскалации упирается в `reg_crypto_network_holds_reason_check` для `chain_observation_needs_review`. Исправление эскалации выходит за рамки 013.

## Вопросы к архитекторам

- Нет.