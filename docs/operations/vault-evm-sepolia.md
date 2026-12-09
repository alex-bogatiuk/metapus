# Vault EVM и Ethereum Sepolia

> **TL;DR:** EVM использует отдельный Vault plugin/mount и отдельный seed;
> preflight проверяет Sepolia RPC, PYUSD contract, Transit authorization и
> tenant-scoped custody до включения outbound policy.
>
> **Тип:** How-To
>
> **Аудитория:** DevOps, Security, Developer, QA
>
> **Связанные:** [Vault TRON production](vault-tron-production.md),
> [добавление blockchain network](../howto/add-blockchain-network.md),
> [Merchant API](../reference/merchant-public-api.md)

---

## Инварианты

- mount называется `evm` и не переиспользует TRON storage;
- `hd_seed` — отдельный 64-byte seed, созданный и переданный вне репозитория,
  shell history, CI output и application environment;
- chain ID задаёт `allowed_chain_ids`, сети, ERC-20 и лимиты комиссий —
  политика транзакций тенанта; своих сетей и токенов в plugin нет;
- worker не получает право читать config/seed или изменять allowlist;
- seed, private keys, Vault token и authorization credentials не сохраняются в
  PostgreSQL и не выводятся в логи;
- production topology содержит минимум два provider ID; любой wrong chain ID
  блокирует весь runtime.

## Регистрация plugin

Тестовый image уже содержит оба бинарника. Зарегистрируйте EVM plugin с
checksum именно установленного файла и включите отдельный mount:

```sh
EVM_SHA256="$(sha256sum /vault/plugins/vault-plugin-secrets-evm | awk '{print $1}')"
vault plugin register -sha256="$EVM_SHA256" secret vault-plugin-secrets-evm
vault secrets enable -path=evm -plugin-name=vault-plugin-secrets-evm plugin
```

Обновление бинарника выполняется отдельной change operation: новый checksum,
повторная регистрация, reload/rollout и readiness. Старый plugin не удаляется,
пока все уже подписанные транзакции не находятся под reconciliation.

## Tenant authorization config

Используйте тот же публичный Transit authorization key и раздельные approval
public keys, которые проверяются control plane. Private material остаётся в
Transit. Подготовьте operator-only JSON:

```json
{
  "schema_version": "evm_tenant_signing_config.v1",
  "authorization_keyring": {
    "transit/metapus-signing-auth-<tenant-id>/v1": "<Ed25519 public key>"
  },
  "policy_public_key": "<public key>",
  "intent_public_key": "<public key>",
  "risk_assessment_public_key": "<public key>",
  "policy_decision_public_key": "<public key>",
  "admin_approval_public_key": "<public key>",
  "risk_approval_public_key": "<public key>",
  "hd_seed": "<base64/hex encoded independent 64-byte seed>",
  "allowed_chain_ids": ["11155111"]
}
```

```sh
curl --fail --silent --show-error \
  -H "X-Vault-Token: $VAULT_TOKEN" -H "Content-Type: application/json" \
  --request POST --data @/secure/operator/evm-tenant-config.json \
  "$VAULT_ADDR/v1/evm/tenants/$TENANT_ID/config/authorization"
```

Все семь публичных ключей должны принадлежать разным ключам. Plugin отклоняет
дубликаты и неканонические chain ID.

## Политика транзакций

Без неё plugin ничего не подписывает (P001, S1). Сеть должна быть в
`allowed_chain_ids`; `network_code` — код сети Metapus, который несёт
авторизация. Лимиты можно только снизить: потолки зашиты в plugin.

| Поле | Потолок и значение по умолчанию |
|---|---|
| `max_priority_fee_wei` | 20 gwei |
| `max_fee_per_gas_wei` | 200 gwei |
| `max_gas_limit_erc20` | 100 000 |
| `max_gas_limit_native` | 21 000 |
| `max_tx_fee_wei` | 0,02 ETH на транзакцию |
| `fee_window_hour_wei` | 0,15 ETH за час, все сети вместе |
| `fee_window_day_wei` | 1 ETH за 24 ч, все сети вместе |

```json
{
  "schema_version": "evm_transaction_policy.v1",
  "revision": 1,
  "chains": {
    "11155111": {
      "network_code": "ETHEREUM-SEPOLIA",
      "erc20_contracts": ["0xCaC524BcA292aaade2DF8A05cC58F0a65B1B3bB9"]
    }
  }
}
```

Запись — в `/v1/evm/tenants/<tenant-id>/config/transaction-policy`, каждая
увеличивает `revision` ровно на один. Окно комиссий — максимум комиссии
(`gasLimit × maxFeePerGas`) по всем сетям в wei их нативной монеты. Замена
транзакции (поколения 2–3) добавляет в окно только прирост к уже учтённому.
`treasury_withdrawal` plugin подписывает только на внешний адрес.

## Derivation и sweep allowlist

Сначала выведите consolidation wallet из EVM mount:

```sh
curl --fail --silent --show-error \
  -H "X-Vault-Token: $VAULT_TOKEN" -H "Content-Type: application/json" \
  --request POST \
  --data '{"chain_id":"11155111","derivation_path":"m/44'\''/60'\''/0'\''/0/0"}' \
  "$VAULT_ADDR/v1/evm/tenants/$TENANT_ID/wallets/derive"
```

Разрешите только ранее выведенный EIP-55 address:

```json
{
  "schema_version": "evm_sweep_destinations.v1",
  "version": "2026-08-21.1",
  "destinations": {
    "11155111": ["<derived EIP-55 consolidation address>"]
  }
}
```

Запись выполняется в
`/v1/evm/tenants/<tenant-id>/config/sweep-destinations`. Readiness публикует
только наличие chain policy, а не seed или private key.

## Бандл политики

Бандл политики (`policy_bundle.v1`, P001 S2) — единственный источник настроек
безопасности тенанта после загрузки первого бандла. Он подписан офлайн-ключом
политики и содержит:
- публичные ключи: следующий офлайн-ключ, ключи согласований и keyring
  авторизации;
- политику согласований `approval_policy.v1` — ту самую JWS, что приложение
  берёт из `CRYPTO_APPROVAL_POLICY_BUNDLE_JWS`; другую плагин не примет;
- политику транзакций в формате `config/transaction-policy`;
- адреса казначейства `treasury_destinations` — `treasury_withdrawal`
  разрешён только на них;
- окна выводов `withdrawal_windows`: по каждому токену в его единицах за час
  и за сутки и общее окно тенанта в центах по консервативной цене токена.
  Вывод токена без окна в бандле плагин отклоняет.

Правила:
- бандл подписан тем офлайн-ключом, которому плагин доверяет сейчас: до
  первого бандла — `policy_public_key` из `config/authorization`, дальше —
  ключом из активного бандла;
- ревизия строго растёт; повтор или откат ревизии отклоняется;
- бандл вступает в силу не раньше `effective_from` и только после 72 часов
  работы плагина с этим бандлом в `pending_policy`. Время считается по
  монотонным часам процесса и накапливается между перезапусками; простой и
  перевод системных часов его не сокращают;
- после загрузки первого бандла запись в `config/authorization` и
  `config/transaction-policy` запрещена;
- readiness публикует `policy_bundle_revision`, `pending_policy` (ревизия,
  `effective_from`, оставшееся время работы) и `policy_bundle_locked`.

Подпись на офлайн-машине:

```sh
go run ./cmd/crypto-policy-bundle sign -payload bundle.json -key /secure/offline/policy.key > bundle.jws
go run ./cmd/crypto-policy-bundle verify -jws bundle.jws -public-key <текущий policy_public_key>
```

Утилита печатает ревизию и SHA-256 полезной нагрузки для протокола церемонии.
Загрузка — узкой ролью управления плагином:

```text
POST /v1/evm/tenants/<tenant-id>/config/policy-bundle   {"bundle_jws": "<JWS>"}
```

## Управляющий контур

Включается бандлом с секцией `control` (P001 S3): RP ID отдельного домена
безопасности, origin страниц `control.<домен>` и `approve.<домен>`,
согласующие с их passkey (P-256), ключи владельца `owner_control_keys`,
резервный комплект ключей PS `standby_keys` и флаг этапа 1
`owner_may_unpause_alone`. Без `owner_control_keys` плагин работает как
раньше.

С включённым контуром:
- после старта процесса, unseal или restore плагин не подписывает
  («signer disarmed»), пока не пройдёт `control/reconcile-and-unpause`;
- `control/pause` (без assertion, идемпотентна; можно остановить одну сеть
  через `network`) не меняет ни `control_epoch`, ни `control_nonce`;
- остальные вызовы несут `issued_at`, `expires_at` (не дольше 15 мин, подписан
  не раньше чем за 5 мин) и assertion WebAuthn над challenge =
  SHA-256(`metapus-control-v1|plugin|tenant|epoch|nonce|action|params_digest|issued_at|expires_at`).
  `control_epoch` хранится в Raft, `control_nonce` — только в памяти; оба
  публикуются в readiness и меняются после каждого проверенного вызова,
  поэтому assertion не повторить и после отката снимка;
- плагин считает разных людей, а не ключи: два ключа одного согласующего —
  один человек.

| Вызов | Кто | Что делает |
|---|---|---|
| `control/reconcile-and-unpause` | два человека (два согласующих или согласующий и владелец); на этапе 1 — владелец один | сливает сверку только добавлением: consumed intents, строки и `authorization_id` становятся надгробиями, окна берут максимум по минуте, отзывы ключей и факт переключения PS сохраняются; затем снимает остановку |
| `control/override` `revoke_credential` | один согласующий; последний ключ другого — второй человек или владелец | отзывает passkey |
| `control/override` `lower_windows`, `remove_treasury_address`, `revoke_ps_keys` | два согласующих или владелец | только ужесточает: повышение окон отклоняется |
| `control/cancel-pending-policy` | согласующий, origin control или approve | снимает ожидающий бандл |
| `control/switch-ps-standby` | два согласующих и владелец | необратимо переключает четыре ключа PS на резервные, не больше раза на ревизию бандла |

Контроль часов: если между тиками системные часы ушли от монотонных больше
чем на 5 мин или при старте отстают от последнего сохранённого времени больше
чем на 30 с, плагин останавливает подпись для всех тенантов с включённым
контуром. Сверка продвигает сохранённое время.

Ещё пути:
- `security/events` — отклонённые авторизации, подписи и assertion,
  подмена полей, остановки; основание для остановки тенанта в PS;
- `wallets/inventory` — адреса, выведенные плагином, без ключей;
- `wallets/derive` — не больше 600 новых адресов в час на тенант.

Ответ `tx/sign`, в том числе повторный, содержит несекретные поля для
алертера D_audit: `tx_id`, `authorization_id`, `intent_digest`, `basis_type`,
`basis_id`, `purpose`, `amount_minor_units`, `usd_cents` (округление вверх),
`network`, `contract_address`, `destination_address`, `reused`, `generation`.

## Passkey согласующих и возвраты

**Этап 2 (P001 S7).** Флаг `control.require_approver_assertion` в бандле
включает проверку одобрений самим плагином:
- каждое admin-одобрение несёт `approver_id` и assertion WebAuthn с
  `approve.<домен>` над challenge = SHA-256(`metapus-approve-v1|tenant|intent_digest|policy_decision_digest|approved_at|expires_at`);
- ключ должен принадлежать этому согласующему по бандлу и не быть отозван;
- плагин считает разных людей. Правило политики
  `min_admin_approvers: 2` — уровень 3;
- ключ владельца принимается только второй подписью уровня 3 и только пока
  активные ключи есть меньше чем у двух согласующих.

Бандл этапа 2 заменяет ключи согласований приложения ключами PS и выключает
`owner_may_unpause_alone`.

**Возвраты (S8).** Назначение `treasury_receipt_refund`:
- источник — платформенный кошелёк без `merchant_id`, адрес — внешний;
- только при включённой проверке passkey, всегда два разных согласующих;
- отдельное суточное окно `withdrawal_windows.refund_day_usd_cents`; ноль
  выключает возвраты.

Финальность исходного перевода, токен, сумму и адрес отправителя проверяет
сервер политики.

Связка приложения с сервером политики (режимы `shadow` и `enforce`, миграция
адресов) общая для TRON и EVM: см. [Production-контур Vault и подписи
TRON](vault-tron-production.md#связка-с-сервером-политики).

## Сроки жизни артефактов

Плагин отклоняет артефакт, выпущенный позже чем через 30 с от его часов или
живущий дольше предела: авторизация — 10 мин, intent — 120 ч,
`RiskAssessment`, `PolicyDecision` и `AdminApproval` — 30 мин, `RiskApproval`
— 15 мин. Поле `issued_at` обязательно в авторизации и intent; приложение
ставит его само, поэтому обновлять приложение нужно раньше плагина.

## Custody на mainnet

На mainnet-сети плагин подписывает только при включённом
`merchant_custody.v1` для этой сети. Readiness публикует сети, где он
обязателен, в `merchant_custody_required_networks`, и worker не стартует, пока
custody там не включён. Mainnet для EVM — любая сеть политики транзакций без `"testnet": true`.

## Worker policy и preflight

Отрендерите `deployments/vault-test/worker-policy.hcl.template` с точным tenant
UUID. Wildcard запрещён. Worker получает `config/readiness`, `wallets/derive`
и `tx/sign` для mount `evm`, но не operator config paths.

Runtime config:

```env
APP_ENV=staging
VAULT_ADDR=http://vault-proxy:8100
CRYPTO_AUTH_SIGNER=transit
CRYPTO_TRANSIT_MOUNT=transit
CRYPTO_CHAIN_CONFIG_FILE=/run/config/crypto-chains.json
CRYPTO_PREFLIGHT_NETWORK_CODE=ETHEREUM-SEPOLIA
```

Запустите `cmd/crypto-preflight`. Gate проверяет chain ID, finalized tag,
`eth_feeHistory`, bytecode/name/symbol/decimals PYUSD, startup nonce
reconciliation и EVM custody readiness. Затем проверьте Admin runtime status.

## Rollout и rollback

1. Миграции до `ExpectedSchemaVersion` текущего бинарника (9), plugin и RPC config при выключенной сети.
2. Preflight inactive network.
3. Catalog network/token active, outbound policy и wallet allocation выключены.
4. Inbound ETH/PYUSD для тестовых tenants.
5. JIT и sweeps с минимальными limits, затем withdrawals/treasury.

Rollback запрещает новые allocations и outbound intents. Watcher,
confirmations, reconciliation и byte-identical resend уже подписанных
транзакций продолжают работать. При nonce divergence, deep reorg или reorg
проведённого payment сеть остаётся на hold до security/finance resolution.


## Проверка RPC ingestion

Настройки operation routing, параллельного native prefetch и отдельный read-only
`crypto-preflight -mode ingestion` описаны в [RPC ingestion runbook](rpc-ingestion.md).
Balance preflight выполняется при остановленном worker; ingestion preflight — при живом.
