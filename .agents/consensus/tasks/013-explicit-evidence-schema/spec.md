# 013 — Явная схема доказательства и вид события в крипто

> План: `.agents/consensus/tasks/010-command-boundaries/spec.md#что-не-входит` (группа 6: кодеки JSON v1, replay и historical evidence) · Статус: agreed (раунд 1 Neon, `design-discussion.md`)

## Зачем
Крипто сейчас угадывает схему доказательства перевода (`BlockchainEvent.DecoderVersion`) и вид события (`EventKind`), если значения нет:
- EVM watcher не ставит `DecoderVersion`, и `EffectiveEvidenceSchema` читает 0 как схему 1.
- Источник доказательства без версии тоже считается схемой 1.
- При сохранении доказательства на сети без строки `sys_crypto_block_ingestion` ожидается схема 1.
- Пустой `EventKind` угадывается по `TokenContract` (`EffectiveEventKind`).
- `RebuildBlockchainEvent` при пустом payload собирает событие из плоских колонок без версии и трассы.

Эти правила оставлены «для старых adapters и persisted replay payloads», но production-данных нет (MVP, `.agents/rules/GLOBAL.md` §0). Срез делает версию и вид обязательными у каждого производителя события и убирает угадывание: событие без них отклоняется на входе и при чтении, а не трактуется молча.

Кодеки `CanonicalizeLegacyV1` и `MarshalLegacyV1NoHTMLEscape` остаются там, где есть (см. «Решения»).

## Что входит
1. **Проверка формы события — домен.** В `domain/crypto` добавить `func (e BlockchainEvent) ValidateEvidenceForm() error`. Она возвращает:
   - `ErrDecoderVersionConflict` (обёрнутый `%w`), если `!ValidTransferEvidenceSchema(e.DecoderVersion)`;
   - то же, если `e.EventKind == EventKindInternalValue && e.DecoderVersion != TRONTransferEvidenceSchema`;
   - новый сентинел `ErrInvalidEventKind` (обёрнутый), если `!e.EventKind.Valid()`.
2. **Производители ставят схему явно** (схема по семейству — только через `TransferEvidenceSchemaFor`):
   - EVM watcher: нативный перевод (`evm/watcher.go` ≈:334) и лог токена (≈:465) — `TransferEvidenceSchemaV1`.
   - EVM funding: `evm/funding/record.go:82` (`BlockchainEvent{}`). Строка ≈:236 — это `chainfunding.ConfirmedTransfer`, у него поля версии нет.
   - `crypto_worker/processor.go` `pollConfirmations`, ветка без verifier (≈:960 и ≈:984): версия из `TransferEvidenceSchemaFor(driver.Network().Family)`.
   - `crypto_repo.BlockIngestionRepo.ExpectedAccountingTransfer` (`block_ingestion.go` ≈:278):
     - без доказательства — версия из `TransferEvidenceSchemaFor(family)`; семейство уже читается тем же запросом;
     - если ещё и `EventKind == internal_value` — `TraceHash`, `TraceIndex` и `CallValueIndex` берутся из `reg_crypto_inbound_chain_events.payload` по `(network_id, tx_hash, event_kind, event_index)` через `RebuildBlockchainEvent`; нет строки или трассы — ошибка чтения (опрос ждёт, hold сети не ставится);
     - с доказательством — как сейчас, версия и трасса из доказательства.
   - `crypto_worker/receipt_intake.go` `expectedInboxTransfer` (≈:158) собирает событие через `RebuildBlockchainEvent` и сохраняет версию и трассу из payload. `Direction = incoming` ставится поверх.
   - `receipttest/receipttest.go` (≈:93-101): `VerificationSource.DecoderVersion = decoder` безусловно, а не только для TRON.
   - Остальные места, где production-код собирает `BlockchainEvent{…}` или `VerificationSource{…}` (`git grep -n "BlockchainEvent{\|VerificationSource{" -- 'internal/configuration/crypto/**/*.go' ':!*_test.go'`), Sol проверяет по одному. Отчёт перечисляет каждое место и решение по нему. `custody_loss_recognition.go:50` — буфер `Scan` для `AccountingTransferBasis`, версия там не нужна.
3. **Где вызывается проверка формы.**
   - Вход наблюдения: `crypto_repo.ChainObservationRepo.capture` (`Capture` и `CaptureShadow`), до `json.Marshal`.
   - Вход блока: `BlockIngestionRepo.CaptureBlock`, для каждого события. Сравнение с версией сети остаётся. `ComparisonSources` shadow-захвата версию не обязаны иметь — их не трогать.
   - Вход верификаторов: `evm.(*TransferVerifier).verifyTransfer` и `tron.(*Driver).verifyTransfer`. Сначала `expected.ValidateEvidenceForm()`, затем `expected.DecoderVersion` сверяется со схемой семейства верификатора (`ErrDecoderVersionConflict`). Существующая проверка TRON `:59` поглощается этой.
   - Доказательство: в `TransferVerification.Validate` форма события — через `ValidateEvidenceForm`. Условия `!ValidTransferEvidenceSchema(v.DecoderVersion) || e.DecoderVersion != v.DecoderVersion` возвращают обёрнутый `ErrDecoderVersionConflict`, а не нетипизированную ошибку.
   - Чтение из JSONB: сразу после `json.Unmarshal` в `crypto_worker/chain_observation.go` (≈:86, `processClaimedChainObservation`), `crypto_repo/worker_status.go` (≈:63, `ListFinalAMLInternalTransfers`) и `RebuildBlockchainEvent`.
   - `crypto_repo/expected_transfer.go` `RouteExpectedTransfer` (≈:33): пустой или неизвестный `EventKind` — ошибка `ErrInvalidEventKind`, а не `false, nil`.
4. **Удаление угадывания.**
   - Удалить `BlockchainEvent.EffectiveEvidenceSchema` (`domain/crypto/block_ingestion.go:53-60`). Все вызовы читают `DecoderVersion`.
   - Удалить `BlockchainEvent.EffectiveEventKind` (`domain/crypto/blockchain_event.go:117-127`). Все вызовы читают `EventKind`.
   - В `TransferVerification.Validate` убрать `if version == 0 { version = TransferEvidenceSchemaV1 }` для источников: версия каждого источника обязана совпасть с версией доказательства.
   - `RebuildBlockchainEvent`: удалить ветку сборки из плоских колонок. Пустой payload (`''`, `{}`, `null`) или payload без `txHash` — ошибка. После разбора — `ValidateEvidenceForm`.
   - `BlockIngestionRepo.saveVerification` (≈:199-205): первый запрос `SELECT decoder_version FROM sys_crypto_block_ingestion WHERE network_id=$1 FOR SHARE` не меняется. Только в ветке `pgx.ErrNoRows` выполняется отдельный обычный `SELECT chain_family FROM cat_blockchain_networks WHERE id=$1` без блокировки, как в `ExpectedAccountingTransfer`. Дальше:
     - `evm` → ожидаемая версия `TransferEvidenceSchemaFor(family)` = 1;
     - `tron` → `ErrDecoderVersionConflict` (TRON без строки ingestion не принимает доказательств);
     - другие семейства → ошибка `ErrUnsupportedEvidenceFamily` из `TransferEvidenceSchemaFor`;
     - сети нет → ошибка.
5. **Теги JSON.**
   - `BlockchainEvent.DecoderVersion` — `json:"decoderVersion"`. Кодек продукта (`encoding/json/v2`) и сейчас пишет `0` при `omitempty`, поэтому байты событий меняются только значением: EVM-наблюдения пишут 1 вместо 0. Комментарий у поля: «схема доказательства; обязательна, см. `ValidateEvidenceForm`».
   - `VerificationSource.DecoderVersion` — `json:"decoderVersion,omitzero"`: у источников доказательства комиссии сети (`network_fee_verifier.go`) версии нет и она не проверяется. `NetworkFeeProof.Digest()` источники не хеширует.
6. **DDL.** В `db/configuration/crypto/00001_crypto_core.sql` у `reg_crypto_chain_observations.event_kind` добавить `CHECK (event_kind IN ('native_value','contract_log','internal_value'))`. Правка — во владеющей миграции конфигурации, до релиза. Проверка: Up → Down → Up на свежей базе.
7. **Тесты и фикстуры.** Где события и источники собираются без версии или вида, добавить их явно:
   - около 26 тестовых файлов с `BlockchainEvent{` и около 15 с `VerificationSource{`;
   - общие хелперы `amlRoutingFixture` / `seedAMLJob` (`aml_routing_integration_test.go`, `aml_jobs_integration_test.go`): TRON-сеть получает строку `sys_crypto_block_ingestion` со схемой 2 и доказательства схемы 2 (или фикстура переходит на семейство `evm` со схемой 1 — на выбор Sol, по смыслу тестов);
   - `accountingProof` (`accounting_effect_integration_test.go`) — версии у источников;
   - фикстуры, вставляющие строки inbox без payload, — с payload.
   `TestTransferEvidenceKeepsOrdinaryEconomicsAndBindsInternalTrace` проверяет тот же смысл («версия не входит в хеш обычного перевода»), но на версиях 1 и 2.
8. **Платформенные комментарии.** Из `internal/core/json/compat_v1.go`, `pkg/sdk/json/json.go` и имени теста `internal/core/json/json_test.go:166` убрать имя поставщика конфигурации (iTRX). Писать «тело запроса внешнего поставщика с HMAC». Экспортируемые имена и `sdk.APIVersion` не меняются.

## Что не входит
- Кодеки JSON v1 (`pkg/sdk/json.CanonicalizeLegacyV1`, `MarshalLegacyV1NoHTMLEscape`) не переносятся и не переименовываются, см. «Решения». Переход подписываемого fingerprint на другой канонический формат (например, RFC 8785) — отдельный синхронный срез с `vault-sign-plugins/evm` и `vault-sign-plugins/tron`.
- Перенос крипто в `configurations/crypto` — срез 3 группы 6.
- `IngestionRPCCheckResult.DecoderVersion` (`domain/crypto/ingestion_monitor.go:61`): это отчёт монитора, а не доказательство.
- `COALESCE(decoder_version, 2)` в `bootstrap/builder.go:112` и `crypto_integration_repo/rpc_configuration.go:49`. Это версия RPC-конфигурации сети, которая входит в хеш конфигурации (`:92`) для всех семейств, а не схема доказательства события. Её смысл для EVM — отдельный вопрос.
- `DEFAULT 'native_value'` у `event_kind` в `doc_crypto_payments`, `reg_crypto_*` (`00001_crypto_core.sql:2105,2199`, `00002_crypto_outbound.sql:1339,1577`) и `DEFAULT '{}'` у `reg_crypto_inbound_chain_events.payload`. Это значения по умолчанию при вставке строк, а не чтение события. Отказ от них требует пройти все INSERT и фикстуры, поэтому это отдельный срез. Записывается в «Что не входит», чтобы не потерять.
- Схема TRON (2), формат хеша `EconomicsHash` и golden-векторы не меняются.

## Решения
- **Кодеки остаются в платформе.**
  - `encoding/json` v1 разрешён только в `internal/core/json` и в фасадах `vault-sign-plugins/{evm,tron}/internal/json` (`TestEncodingJSONV1IsIsolatedToCompatibilityFacades`, `internal/architecture/dependencies_test.go:227`). Перенос `CanonicalizeLegacyV1` в крипто нарушит это правило, копия — тоже.
  - Имя «LegacyV1» точное: функция воспроизводит байты `encoding/json` v1, а не устаревший путь.
  - Потребители — действующие byte-контракты, а не исторические:
    - `CanonicalUnsignedFingerprint` (`domain/crypto/chain.go:320`). Схема 1 у него единственная, а парные верификаторы живут в отдельных Go-модулях `vault-sign-plugins/evm` и `vault-sign-plugins/tron`. Межмодульный контракт подписи меняется только синхронно.
    - HMAC тела внешнего поставщика (`resources/itrx/client.go:293`). Байты задаёт поставщик.
  - Кода нет. Решение записывается в документацию.
- **Схема 1 — действующий формат EVM, а не «историческое отсутствие версии».** Поэтому 1 ставится явно, а 0 — ошибка. Вариант «0 как синоним 1» отвергнут: это и есть угадывание. По 0 нельзя отличить EVM от забытой версии.
- **Пара «схема 1 + internal_value» запрещена формой.** Внутренние переводы бывают только в TRON со схемой 2 (DDL `00004_crypto_custody.sql:3581`, `accounting_effect.go:50-53`, оба верификатора). Без запрета `EconomicsHash` молча считал бы для такого события хеш без трассы.
- **Проверка формы стоит на каждой границе, где данные становятся событием** (паттерн «Разбор на границе»):
  - захват наблюдения и блока;
  - вход верификаторов — так ловится забытая версия у восстановленного ожидаемого события;
  - доказательство;
  - чтение JSONB.
  Глубже по конвейеру событие уже проверено.
- **Ожидаемый TRON internal_value-перевод без доказательства несёт трассу из inbox.** Иначе после явной схемы 2 `matchVerifiedTransfer` сравнил бы хеш без трассы с реальным, вернул бы `ErrVerificationMismatch`, и `pollConfirmations` поставил бы hold на всю сеть (Neon N1). Сейчас этот путь вечно ждёт на `ErrDecoderVersionConflict`. Срез чинит и это: верификатор получает полную идентичность.
- **`saveVerification` без новых блокировок.** Семейство читается обычным `SELECT` только при отсутствии строки ingestion. `FOR SHARE` на сети добавил бы блокировку в обратном порядке относительно `EnsureCutover` (сеть → кошельки → ingestion), а `LEFT JOIN … FOR SHARE` в PostgreSQL недопустим (SQLSTATE 0A000). Смена `chain_family` у сети с данными — вне среза.
- **`EffectiveEventKind` убирается в том же срезе.** Это тот же класс угадывания. Все производители уже ставят `EventKind`, а проверка формы на входе и при чтении не пропускает пустой вид. Без неё удалять было бы опасно: пустой вид поменял бы `EconomicsHash`.
- **Миграция — только CHECK.** Production-данных нет. Payload EVM-наблюдений пишет `"decoderVersion":1` вместо `0`. Доказательства EVM уже писали 1 (`evm/transfer_verifier.go:174`). Ключ дедупликации наблюдения — хеш payload. Он меняется для новых записей одинаково, поэтому повтор события даёт тот же ключ. `evidenceHash`, `EconomicsHash`, golden-векторы TRON и AML `request_payload` (`00003_crypto_aml.sql:240`) JSON события не хешируют.

## Сквозные механизмы платформы
| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции трёх историй (`db/migrations/README.md`), существующие данные и объекты без новых строк | Миграция конфигурации `00001_crypto_core.sql`: CHECK на `reg_crypto_chain_observations.event_kind`, правка во владеющей миграции до релиза. Payload EVM-наблюдений: `decoderVersion` 1 вместо 0. Строки inbox без payload и наблюдения без версии теперь ошибка чтения, а не угадывание. Старых данных нет (MVP) |
| HTTP API: тела запросов и ответов, пропуск поля / `null` / пустое значение, сгенерированные контракты фронта (`http-contracts`) | Не затрагивает: `BlockchainEvent` не отдаётся по HTTP напрямую. Обработчики (`unidentified_receipt.go`, `merchant_invoice.go`, `treasury_workflow.go`) копируют `EventKind` в свои DTO, их форма не меняется |
| Формы и списки фронта: отображение, очистка значения, черновики форм | Не затрагивает: эти поля фронту не показываются |
| Права: роли, FLS (политики полей), RLS (`auth-security.md`) | Не затрагивает: права на события и доказательства не меняются |
| Фильтры, поиск в списке, `isNull`/`isNotNull` (`filtering.md`) | Не затрагивает: в списках этих полей нет |
| Поиск ссылок и связанные документы (`related-documents.md`) | Не затрагивает |
| Удаление помеченных: план удаления, блокировки, циклы ссылок (`marked-deletion.md`) | Не затрагивает |
| Загрузка и выгрузка XLSX (`data-import.md`) | Не затрагивает |
| Проведение, перепроведение, отмена проведения, регистры (`posting-engine.md`) | Не затрагивает напрямую: проведение крипто-платежей получает уже проверенные события. Для валидных событий `EconomicsHash` не меняется |
| Хуки, outbox, автоматизации, уведомления (`automation-engine.md`, `realtime-notifications.md`) | Не затрагивает по замыслу. Sol проверяет через `git grep` по `Publish`/`EnqueueOutbox` в крипто, что outbox-сообщения не несут `BlockchainEvent` целиком, и пишет вывод в отчёт |
| Отчёты и дерево полей (`reporting-system.md`) | Не затрагивает |
| Печатные формы (`printing-system.md`) | Не затрагивает |
| Транзакции и конкурентная запись: версия объекта, блокировки (`transactions.md`) | Новых блокировок нет. `saveVerification` читает семейство обычным `SELECT` только в ветке без строки ingestion, порядок захвата не меняется |
| Многоарендность (`multi-tenancy.md`) | Не затрагивает: запросы идут через querier из контекста, как сейчас |
| `pkg/sdk`: публичный API и его версия | Только комментарий в `pkg/sdk/json/json.go`, без изменения API и `APIVersion` |

## Файлы
| Файл | Что |
|---|---|
| `internal/configuration/crypto/domain/crypto/block_ingestion.go` | удалить `EffectiveEvidenceSchema`; `ValidateEvidenceForm`; `TransferVerification.Validate` без fallback источника, с сентинелами; `EconomicsHash` читает поля напрямую; тег `VerificationSource.DecoderVersion` → `omitzero` |
| `internal/configuration/crypto/domain/crypto/blockchain_event.go` | удалить `EffectiveEventKind`; тег и комментарий `DecoderVersion`; `ErrInvalidEventKind` |
| `internal/configuration/crypto/domain/crypto/wallet_allocation.go` | `RebuildBlockchainEvent` без fallback, с `ValidateEvidenceForm` |
| `internal/configuration/crypto/domain/crypto/accounting_effect.go` | `ValidateEvent` сравнивает `DecoderVersion` |
| `internal/configuration/crypto/infrastructure/blockchain/evm/watcher.go`, `evm/funding/record.go` | явная схема 1 |
| `internal/configuration/crypto/infrastructure/blockchain/evm/transfer_verifier.go`, `tron/transfer_verifier.go` | проверка формы и схемы семейства на входе `verifyTransfer` |
| `internal/configuration/crypto/infrastructure/crypto_worker/processor.go` | `pollConfirmations` без verifier: схема по семейству |
| `internal/configuration/crypto/infrastructure/crypto_worker/receipt_intake.go` | `expectedInboxTransfer` через `RebuildBlockchainEvent` |
| `internal/configuration/crypto/infrastructure/crypto_worker/chain_observation.go` | проверка формы после разбора payload |
| `internal/configuration/crypto/infrastructure/storage/postgres/crypto_repo/block_ingestion.go` | `CaptureBlock`; `saveVerification` (семейство при отсутствии строки); `ExpectedAccountingTransfer` (схема и трасса) |
| `internal/configuration/crypto/infrastructure/storage/postgres/crypto_repo/chain_observation.go` | `capture` вызывает `ValidateEvidenceForm` |
| `internal/configuration/crypto/infrastructure/storage/postgres/crypto_repo/worker_status.go`, `expected_transfer.go` | проверка после разбора; ошибка при неизвестном виде |
| `internal/configuration/crypto/infrastructure/storage/postgres/crypto_repo/receipttest/receipttest.go` | версия источника безусловно |
| остальные вызовы `EffectiveEventKind` / `EffectiveEvidenceSchema` (19 файлов) | читать поле |
| `db/configuration/crypto/00001_crypto_core.sql` | CHECK на `reg_crypto_chain_observations.event_kind` |
| `internal/core/json/compat_v1.go`, `internal/core/json/json_test.go`, `pkg/sdk/json/json.go` | комментарии и имя теста без имени поставщика |
| тестовые файлы и фикстуры | явные `DecoderVersion`, `EventKind`, версии источников, payload inbox, строка ingestion у TRON-фикстуры AML |
| `docs/reference/crypto-canonical-contracts.md`, `docs/reference/json-contracts.md` | см. «Документация» |

## Критерии приёмки
| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | Угадывания больше нет | команда в отчёте Sol | `git grep -nw 'EffectiveEvidenceSchema\|EffectiveEventKind'` пуст. В `domain/crypto` нет ветки `== 0` → `TransferEvidenceSchemaV1`. В `RebuildBlockchainEvent` нет сборки из плоских колонок. Вывод команд — в отчёте |
| 2 | Форма события проверяется | `domain/crypto` · `TestValidateEvidenceFormRequiresSchemaAndKind` | Табличный тест. `nil`: (1, native), (1, contract_log), (2, native), (2, contract_log), (2, internal). `ErrDecoderVersionConflict` через `errors.Is`: версии 0, 3, -1 и пара (1, internal). `ErrInvalidEventKind`: вид `""` и `"other"` |
| 3 | Доказательство требует версию у события и у каждого источника | `domain/crypto` · `TestTransferVerificationRejectsImplicitSchema` | Проходят `Validate`: валидное EVM-доказательство (схема 1 у события, доказательства и обоих источников) и валидное доказательство отсутствия (`CanonicalityOrphaned`, `EventTypeReorg`, `Outcome:"absent"`). `ErrDecoderVersionConflict`: `Event.DecoderVersion = 0`, `Sources[1].DecoderVersion = 0`, EVM с источником схемы 2, TRON (схема 2) с источником схемы 1, `v.DecoderVersion = 0`. `ErrInvalidEventKind`: `Event.EventKind = ""`. Отдельно: `NetworkFeeProof` с источниками без версии остаётся валидным (`ValidateReceipt` или его аналог), а `json.Marshal(VerificationSource{})` не содержит `decoderVersion` |
| 4 | EVM watcher ставит схему 1 у нативного перевода и у лога токена | `infrastructure/blockchain/evm` · `TestWatcherEmitsNativeTransferWithSchemaV1`, `TestTokenWatcherEmitsContractLogWithSchemaV1` (новые или расширенные существующие) | В sink отдано ровно одно событие (`require.Len(events, 1)`): реальный нативный перевод и реальный лог ERC-20 `Transfer`. У события `DecoderVersion == TransferEvidenceSchemaV1`, `EventKind` — `native_value` и `contract_log` соответственно, `ValidateEvidenceForm() == nil` |
| 5 | Захват наблюдения отклоняет событие без версии или вида и ничего не пишет | `crypto_repo` · `TestEvidenceSchemaObservationCaptureRejectsImplicitForm` (integration) | `Capture` и `CaptureShadow`: `DecoderVersion = 0` → `ErrDecoderVersionConflict`; пустой `EventKind` → `ErrInvalidEventKind`; число строк `reg_crypto_chain_observations` по сети не меняется. Валидное событие схемы 1 сохраняется обоими методами, `payload->>'decoderVersion' = '1'`. Прямой INSERT с `event_kind = 'other'` падает на CHECK |
| 6 | Сохранение доказательства выводит ожидаемую версию из семейства | `crypto_repo` · `TestEvidenceSchemaVerificationFollowsNetworkFamily` (integration) | EVM-сеть без строки ingestion: схема 1 сохраняется, схема 2 → `ErrDecoderVersionConflict`. TRON-сеть без строки: схемы 1 и 2 → `ErrDecoderVersionConflict`. TRON-сеть со строкой (версия 2): схема 2 сохраняется, схема 1 → конфликт. Сеть семейства `ton` без строки → `ErrUnsupportedEvidenceFamily` |
| 7 | Ожидаемый перевод несёт схему и трассу | `crypto_repo` · `TestEvidenceSchemaExpectedTransferCarriesFamilySchema` (integration) | `ExpectedAccountingTransfer` для платежа без `VerificationID`: EVM → `DecoderVersion == 1`; TRON contract_log → `== 2`; TRON internal_value → `== 2` с `TraceHash` и `CallValueIndex` из inbox-строки, а без inbox-строки — ошибка. С `VerificationID` — версия из сохранённого доказательства |
| 8 | Верификаторы не принимают событие без формы и с чужой схемой | `infrastructure/blockchain/evm` · `TestTransferVerifierRejectsImplicitSchema`; `infrastructure/blockchain/tron` · `TestTRONVerifierRejectsImplicitSchema` | EVM: ожидаемое событие со схемой 0 или 2 → `ErrDecoderVersionConflict`, с пустым видом → `ErrInvalidEventKind`, RPC не вызывается. TRON: то же для схем 0 и 1 и для native, и для contract_log. TRON internal_value с полной трассой проходит до чтения блока |
| 9 | Захват блока TRON проверяет форму атомарно | `crypto_repo` · `TestTRONBlockCaptureAtomicFenceProofAndTargetRegistration` (дополнить) и `TestTRONShadowStoresAuditWithoutFinancialInboxOrEvidence` (дополнить) | Блок с валидным первым и невалидным вторым событием (пустой вид → `ErrInvalidEventKind`; затем немониторируемое событие со схемой 1 → `ErrDecoderVersionConflict`): после ошибки 0 доказательств, 0 наблюдений, `last_block` прежний. Shadow: валидное событие с источниками сравнения без версии сохраняется, невалидное отклоняется |
| 10 | Чтение отклоняет событие без формы | `domain/crypto` · `TestRebuildBlockchainEventRequiresPayload`; `crypto_worker` · проверка в существующем тесте обработки наблюдений или новый `TestChainObservationRejectsImplicitPayload` | `RebuildBlockchainEvent`: payload `''`, `{}`, `null`, payload без `txHash` и payload со схемой 0 → ошибка; полный payload сохраняет трассу и версию, а confirmations, finality и canonicality берутся из строки. Наблюдение с payload схемы 0 не обрабатывается как событие (ошибка или терминальный статус — как у битого payload сейчас) |
| 11 | Ожидаемые события из воркера несут схему | `crypto_worker` · `TestExpectedInboxTransferKeepsPayloadIdentity` (unit) и проверка `pollConfirmations` без verifier (unit или в существующем интеграционном) | `expectedInboxTransfer` для TRON internal_value из payload сохраняет `DecoderVersion = 2`, `TraceHash`, `CallValueIndex`, а `Direction = incoming`. События `pollConfirmations` без verifier имеют схему своего семейства |
| 12 | Хеш экономики не изменился для валидных событий | `infrastructure/blockchain/tron` · `TestCanonicalTransferEvidenceGolden` (векторы без изменений); `domain/crypto` · `TestTransferEvidenceKeepsOrdinaryEconomicsAndBindsInternalTrace` | Golden-векторы те же байт в байт. Обычный перевод даёт одинаковый хеш на схемах 1 и 2, внутренний TRON привязан к трассе |
| 13 | Существующие сценарии крипто проходят | gates: unit крипто и `integration` задачи (полные пакеты крипто) | Без регрессий. Фикстуры AML (`amlRoutingFixture`) и `accountingProof` переведены на явные версии |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/... ./internal/core/json/... ./pkg/sdk/...
go test -short ./internal/configuration/crypto/...
golangci-lint run --new-from-rev=HEAD ./internal/configuration/crypto/... ./internal/core/json/... ./pkg/sdk/json/...
git grep -nw 'EffectiveEvidenceSchema\|EffectiveEventKind'   # пусто
```

Интеграционные тесты (файл `integration` задачи, его запускают gates; все пакеты крипто):
```bash
METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable \
  go run ./cmd/integration-test <аргументы из integration>
```

## Документация
- `docs/reference/crypto-canonical-contracts.md`:
  - Строку «Исторические events» заменить: «Схема события | `decoderVersion` обязателен: EVM — 1, TRON — 2; `internal_value` — только 2 | Событие без схемы или вида отклоняется при захвате наблюдения и блока, на входе верификатора, в доказательстве и при чтении JSONB; отсутствие не трактуется как схема 1».
  - Строки «Подписываемый unsigned fingerprint» и «iTRX HMAC» оставить. После таблицы добавить абзац: кодеки `*LegacyV1` воспроизводят байты `encoding/json` v1 и живут в платформенном фасаде по правилу изоляции JSON v1. Это действующие контракты, а не путь совместимости. Fingerprint парно проверяют `vault-sign-plugins/evm` и `vault-sign-plugins/tron`, и смена формата — отдельный синхронный срез.
  - Абзац «Новый TRON capture всегда задаёт схему 2 явно…» дополнить: EVM watcher, funding, опрос подтверждений и восстановление ожидаемого перевода задают схему явно по семейству (`TransferEvidenceSchemaFor`). Ожидаемый TRON internal_value-перевод берёт трассу из inbox.
- `docs/reference/json-contracts.md` (≈:40-41): ту же формулировку про `*LegacyV1` — «байты `encoding/json` v1 для действующих внешних контрактов», без «исторических bytes».
- Комментарии в коде: у `DecoderVersion`, у `TransferEvidenceSchemaFor` (единственный способ получить схему по семейству) и у `RebuildBlockchainEvent`. Убрать упоминания «old adapters / persisted replay payloads».
