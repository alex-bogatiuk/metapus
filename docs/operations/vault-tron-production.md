# Production-контур Vault и подписи TRON

> **TL;DR:** Worker подписывает authorization, а API — пять approval-артефактов через tenant/role-scoped Vault Transit keys; оба процесса обращаются к Vault только через tokenless Proxy с одноразовым AppRole bootstrap.
>
> **Тип:** How-To
>
> **Аудитория:** DevOps, Security, Developer, QA
>
> **Связанные:** [полный production deployment](production-deployment.md),
> [тестирование криптопроцессинга](../crypto/crypto-processing-test-scenarios.md)

---

Этот runbook описывает реализованную в Metapus границу подписи:

```text
metapus-worker -> выделенный Vault Proxy -> Transit + TRON plugin
```

Это компонентный runbook signing boundary, а не полный production deployment.
Требования к release, PostgreSQL, edge, rollout/rollback, backup/restore,
monitoring и Mainnet gate находятся в
[production-deployment.md](production-deployment.md).

Приложение не получает Vault token. Vault Proxy аутентифицируется через AppRole
с одноразовым response-wrapped SecretID, продлевает периодический service token
и принудительно заменяет любой токен, переданный клиентом.

> Профиль Compose `vault-test` предназначен только для Nile и одноразовых
> тестовых кошельков. В нём запрещено хранить средства с реальной стоимостью.
> Mainnet требует отдельного Vault-сервиса или VM, независимого хранения unseal
> material и проверенных резервных копий.

> 🔗 **Fintech Insight: граница подписи**
>
> `SigningAuthorization` является неизменяемым одноразовым intent. Worker не
> владеет экспортируемым authorization key, а TRON plugin проверяет business
> intent, approval policy и destination до ECDSA-подписи. Компрометация worker
> не должна позволять изменить Vault config, расширить sweep allowlist или
> превратить одно одобрение в несколько blockchain-транзакций.

## Runtime-контракт

Worker в production использует только:

```env
VAULT_ADDR=http://vault-proxy:8100
CRYPTO_AUTH_SIGNER=transit
CRYPTO_TRANSIT_MOUNT=transit
```

`VAULT_TOKEN` и `CRYPTO_SIGNING_AUTH_PRIVATE_KEY` должны отсутствовать. При
`APP_ENV=production` worker завершает запуск, если задана хотя бы одна из этих
переменных либо выбран local signer.

## Запуск тестового Vault

Команды ниже выполняются из `single-tenant-deployment`. Для
`deployments/single-tenant` скорректируйте относительные пути.

1. Сгенерируйте краткоживущий тестовый TLS-комплект:

   ```sh
   sh ../deployments/vault-test/generate-test-tls.sh ./vault-test/tls
   ```

   На Linux VM дайте непривилегированному пользователю Vault внутри
   зафиксированного образа доступ к server key. Перед сменой версии образа
   повторно проверьте UID/GID:

   ```sh
   sudo chown 100:1000 ./vault-test/tls/server.key
   sudo chmod 0400 ./vault-test/tls/server.key
   ```

2. Запустите только Vault:

   ```sh
   docker compose --profile vault-test up -d --build vault-test
   ```

3. Выполните `vault operator init`. Все unseal shares и initial root token
   сохраните вне репозитория и тестовой VM. Их запрещено помещать в `.env`,
   историю shell, вывод CI или Compose volumes.

4. Выполните ручной `vault operator unseal`. Raft volume персистентен, но в
   тестовом контуре намеренно нет упрощённого auto-unseal.

Настройте операторский Vault CLI:

```sh
export VAULT_ADDR=https://127.0.0.1:8200
export VAULT_CACERT="$PWD/vault-test/tls/ca.crt"
```

### Особенности образа и Windows

- `generate-test-tls.sh` использует временный extfile, поскольку `/dev/stdin`
  несовместим с частью окружений Git Bash/Windows.
- Образ запускается от пользователя `vault`; `/vault/data` должен принадлежать
  ему, иначе Integrated Raft не откроет storage.
- В Compose команда Vault должна оставаться `command: ["server"]`. Entry point
  сам читает `/vault/config`; повторный `-config` создаёт дублирующий listener.
- Bootstrap-файлы на Windows записывайте в UTF-8 без BOM. UTF-16 или BOM
  приводят к ошибке `configured Vault token contains non-printable characters`.

## Регистрация secrets engines и TRON plugin

Вычислите checksum plugin внутри образа, зарегистрируйте его и подключите оба
secrets engine:

```sh
PLUGIN_SHA256="$(docker compose --profile vault-test exec -T vault-test sha256sum /vault/plugins/vault-plugin-secrets-tron | awk '{print $1}')"
vault plugin register -sha256="$PLUGIN_SHA256" secret vault-plugin-secrets-tron
vault secrets enable transit
vault secrets enable -path=tron -plugin-name=vault-plugin-secrets-tron plugin
vault auth enable approle
```

Версии Vault и plugin image должны быть зафиксированы в исходном коде.
Обновление выполняется как отдельная проверенная операция; тег `latest`
запрещён.

## Подготовка tenant

Во всех примерах используется канонический UUID:

```sh
TENANT_ID=00000000-0000-0000-0000-000000000001
TRANSIT_KEY="metapus-signing-auth-$TENANT_ID"
```

Создайте неэкспортируемый Ed25519 key. Plaintext backup, deletion и
автоматическая ротация должны оставаться выключенными:

```sh
vault write "transit/keys/$TRANSIT_KEY" \
  type=ed25519 \
  exportable=false \
  allow_plaintext_backup=false \
  auto_rotate_period=0
vault write "transit/keys/$TRANSIT_KEY/config" deletion_allowed=false
```

Создайте ещё пять отдельных ключей для approval pipeline. Их private material
никогда не экспортируется в API, worker, environment или secret files:

```sh
for ROLE in intent risk-assessment policy-decision admin-approval risk-approval; do
  KEY="metapus-approval-$ROLE-$TENANT_ID"
  vault write "transit/keys/$KEY" \
    type=ed25519 exportable=false allow_plaintext_backup=false auto_rotate_period=0
  vault write "transit/keys/$KEY/config" deletion_allowed=false
  vault read "transit/keys/$KEY"
done
```

Public keys актуальных версий запишите в соответствующие поля plugin config и
в `CRYPTO_*_SIGNING_PUBLIC_KEY` worker. API получает только policy public key,
signed policy bundle и доступ Proxy к точным `transit/keys/...` и
`transit/sign/...` путям своего tenant.

Прочитайте metadata ключа, выберите максимальную числовую версию в `data.keys`
и сформируйте:

```text
kid = transit/metapus-signing-auth-<tenant-uuid>/v<version>
```

Для Ed25519 скопируйте `public_key` этой версии в keyring plugin. Plugin
принимает PEM-представление Vault, а также raw Ed25519 public key в base64 или
hex. Подготовьте вне репозитория JSON:

```json
{
  "schema_version": "tron_tenant_signing_config.v3",
  "authorization_keyring": {
    "transit/metapus-signing-auth-00000000-0000-0000-0000-000000000001/v1": "<transit public key>"
  },
  "policy_public_key": "<base64 Ed25519 public key>",
  "intent_public_key": "<base64 Ed25519 public key>",
  "risk_assessment_public_key": "<base64 Ed25519 public key>",
  "policy_decision_public_key": "<base64 Ed25519 public key>",
  "admin_approval_public_key": "<base64 Ed25519 public key>",
  "risk_approval_public_key": "<base64 Ed25519 public key>",
  "hd_seed": "<encoded 64-byte BIP-39 seed>"
}
```

Запишите конфигурацию operator token:

```sh
curl --fail --silent --show-error \
  --cacert "$VAULT_CACERT" \
  --header "X-Vault-Token: $VAULT_TOKEN" \
  --header "Content-Type: application/json" \
  --request POST \
  --data @/secure/operator/tenant-signing-config.json \
  "$VAULT_ADDR/v1/tron/tenants/$TENANT_ID/config/authorization"
```

Offline policy key, пять approval Transit keys и authorization key должны
различаться.

## Sweep destinations

Сначала выведите consolidation wallet через tenant path plugin с operator-only
token. Затем разрешите только ранее выведенные адреса:

```json
{
  "schema_version": "tron_sweep_destinations.v1",
  "version": "2026-07-21.1",
  "destinations": {
    "tron_nile": ["<derived consolidation address>"]
  }
}
```

Endpoint записи:

```text
POST /v1/tron/tenants/<tenant-id>/config/sweep-destinations
```

Plugin отклоняет внешний адрес, адрес другого tenant и адрес другой сети.
Worker policy не позволяет читать или изменять allowlist.

## Политика транзакций

Без политики транзакций plugin ничего не подписывает (P001, S1). Она задаёт
белый список TRC-20 и лимиты комиссий тенанта. Лимиты можно только снизить:
потолки зашиты в plugin.

| Поле | Потолок и значение по умолчанию |
|---|---|
| `max_fee_limit_sun` | 50 TRX на транзакцию TRC-20 |
| `max_activation_cost_sun` | 2 TRX на активацию |
| `max_native_funding_sun` | 100 TRX на `native_funding` |
| `fee_window_hour_sun` | 500 TRX за час на тенант |
| `fee_window_day_sun` | 3 000 TRX за 24 ч на тенант |

```json
{
  "schema_version": "tron_transaction_policy.v1",
  "revision": 1,
  "trc20_contracts": {
    "tron_mainnet": ["TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t"]
  }
}
```

```text
POST /v1/tron/tenants/<tenant-id>/config/transaction-policy
```

Каждая запись увеличивает `revision` ровно на один. Readiness публикует
`transaction_policy_configured` и `transaction_policy_revision`.

Что plugin проверяет при подписи:
- `raw_data` не больше 512 байт и закодирован канонически: без неизвестных и
  повторяющихся полей, `txID` — SHA-256 полученных байтов;
- пустые memo (`data`), `scripts` и `auths`; у контракта нет `provider`,
  имени и `Permission_id`, `type_url` совпадает с типом;
- старшие 12 байт адреса в данных TRC-20 нулевые;
- TRC-20 — только из белого списка, `fee_limit` не выше лимита; у TRX-перевода
  и активации `fee_limit` пустой;
- верхняя оценка стоимости (fee_limit, bandwidth по 1 000 sun за байт,
  создание аккаунта 1,1 TRX) идёт в часовое и суточное окна тенанта;
- `activation` — только на выведенный этим mount кошелёк тенанта,
  `treasury_withdrawal` — только на внешний адрес.

Лимит комиссии сети в Metapus (`perTransactionMaxFeeMinor`) держите не выше
`max_fee_limit_sun`, иначе plugin откажет в подписи TRC-20.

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
POST /v1/tron/tenants/<tenant-id>/config/policy-bundle   {"bundle_jws": "<JWS>"}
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

Intent возврата называет входящий перевод (`receipt`: хеш транзакции, вид и
номер события, как их записал приём платежей); плагины без него возврат не
подписывают, у остальных назначений поле запрещено. Сервер политики до
показа людям читает перевод через оба своих RPC (`PS_CHAINS`):
- перевод окончательный (TRON — есть на solidity-узле, EVM — блок не новее
  `finalized`) и успешный, оба RPC видят одно и то же; иначе приложение
  получает 503 и подаёт intent позже;
- перевод пришёл на кошелёк тенанта, токен тот же;
- сумма возвратов по переводу не больше пришедшей: резерв снимается отказом
  согласующего или истечением intent, одобренный остаётся навсегда.

**Адрес возврата.** Возврат идёт одним из трёх путей:
- **отправителю** — на адрес, с которого пришёл перевод;
- **по подписи отправителя** — на другой адрес, если отправитель подписал
  запрос ключом адреса, с которого пришёл перевод. В форме возврата оператор
  получает ссылку на страницу PS (`PS_REFUND_PROOF_URL`) и передаёт её
  плательщику. Там тот подписывает сообщение кошельком: EVM — `personal_sign`
  (EIP-191), TRON — `signMessageV2`; есть и вставка подписи вручную. PS
  восстанавливает адрес из подписи и сверяет его с отправителем, прочитанным
  через оба RPC. Ссылка живёт 7 дней и сгорает после 10 неверных подписей;
  подписавший отправитель — уведомление P2;
- **вручную** — на адрес, за который ручаются только согласующие (переводы с
  бирж: биржа запрос не подпишет). Такой возврат — P1 при подаче. Согласующие
  видят на телефоне пометку «ручной возврат» и могут одобрить его не раньше
  чем через задержку от первой подачи возврата этого перевода на этот адрес
  (новая подача её не сбрасывает, отказ — сбрасывает). Лимиты: один возврат и
  сумма одобренных ручных возвратов за 24 часа. По умолчанию 48 часов,
  1 000 USD и 3 000 USD; меняются переменной PS `PS_MANUAL_REFUND`
  (`48h,1000,3000`, задержка от 1 до 96 часов, intent живёт 120). Подпись,
  полученная во время задержки, снимает её.

Ручной путь — принятый риск: сговор или взлом двух согласующих уводит не
больше лимита в сутки и только из реальных неопознанных поступлений, а
задержка и P1 дают время остановить вывод.

На телефоне видно, когда и на какой кошелёк пришёл перевод. Возврат
поступления, пришедшего внутренним переводом (TRON internal transaction), не
поддерживается: приложение такой intent не строит.

Приложение подписывает возврат назначением `treasury_receipt_refund` (документ
казначейства с назначением `receipt_refund`). До этапа 2 плагин такие
авторизации отклоняет: возвраты включаются вместе с passkey согласующих.

## Связка с сервером политики

Роль `approval-signer` и API говорят с сервером политики (PS) токеном
приложения. Переменные:

| Переменная | Значение |
|---|---|
| `CRYPTO_POLICY_SERVER_MODE` | `off` (по умолчанию), `shadow` или `enforce` |
| `CRYPTO_POLICY_SERVER_URL` | адрес PS, например `https://ps.<домен>` |
| `CRYPTO_POLICY_SERVER_TOKEN_FILE` | файл с токеном приложения (`PS_APP_TOKEN_FILE` на стороне PS) |

**`shadow` (этап 1).** Приложение согласует как раньше. После публикации
решения `approval-signer` отправляет тот же intent в PS и пишет в лог, совпало
ли решение (`policy server shadow decision agrees`) или нет (`... differs`).
Отказ PS выплату не останавливает. Раз в минуту `approval-signer` сообщает PS
адреса вывода мерчантов; PS игнорирует уже известные.

**Миграция адресов (за 5–7 дней до этапа 2).**
1. Оператор PS открывает окно импорта для тенанта:
   `POST /v1/operator/address-import` с `{"tenant_id": "...", "hours": 24}`
   (токен оператора, окно не длиннее 72 ч).
2. Включите `shadow`: первая же синхронизация загрузит все адреса. В окне они
   не считаются в лимит заморозки; владельцы со сверенными контактами получат
   ссылку на подтверждение.
3. После окна новые адреса снова считаются: больше 3 в сутки на тенант или 2 на
   мерчанта замораживают добавление, снимают заморозку два согласующих.

Без окна первая синхронизация упрётся в заморозку: в логе
`policy server address sync failed` с `policy server froze adding withdrawal
addresses`.

**`enforce` (этап 2).** Включается вместе с бандлом этапа 2:
- приложение подписывает только intent (срок 120 ч) и отправляет его в PS;
- уровень 1 — PS сразу возвращает `RiskAssessment`, решение и `RiskApproval`;
  приложение проверяет их ключами PS и переводит заявку в `approved`;
- уровни 2 и 3 — заявка ждёт в `pending_approval`. PS шлёт согласующим
  ссылку `https://approve.<домен>/approve/<digest>`: страница показывает
  сумму и адрес так, как их знает PS, и подписывает решение passkey
  согласующего (уровень 2 — один человек, уровень 3 и возврат — два разных).
  Кнопка «Одобрить» в приложении после этого забирает артефакты PS и
  проводит бизнес-одобрение; до одобрения в PS она отвечает 409.
  Собственный ключ одобрения администратора приложение не использует;
- одобрения людей живут 30 минут от начала раунда: оператору приложения
  нужно нажать «Одобрить» до их истечения. Если не успел, PS снова ставит
  заявку в ожидание и зовёт согласующих; в лимитах выплата считается один
  раз;
- отказ PS — ошибка задания подписи, заявка уходит на ручной разбор.

Права PS в Vault — `deployments/vault-test/policy-server-policy.hcl.template`:
ключи Transit `…-ps-<tenant>`, `wallets/inventory`, `control/pause` и
`security/events` обоих плагинов. Подписать транзакцию, вывести кошелёк,
снять остановку или загрузить бандл PS не может; это проверяет
`verify-role-acl.sh`. Наблюдатель PS раз в минуту сверяет исходящие переводы
кошельков тенанта с решениями и при переводе без решения останавливает
тенант во всех плагинах.

Сервисы P001 для тестового стенда — `single-tenant-deployment/docker-compose.p001.yml`
(профиль `p001`): PS со своей PostgreSQL и журналом, алертер D_audit,
страницы D_owner и пересыльщик вебхуков стенда в Telegram
(`deployments/stand-webhook-relay`). Со встроенным тестовым Vault профиль
`p001-vault` добавляет PS собственный Vault Proxy (`vault-proxy-policy`,
AppRole `metapus-policy-server`, `deployments/vault-test/proxy-policy.hcl`).
В production каждый из них живёт в своём аккаунте.

В режиме `enforce` переменные `CRYPTO_RISK_ASSESSMENT_SIGNING_PUBLIC_KEY`,
`CRYPTO_POLICY_DECISION_SIGNING_PUBLIC_KEY`,
`CRYPTO_ADMIN_APPROVAL_SIGNING_PUBLIC_KEY` и
`CRYPTO_RISK_APPROVAL_SIGNING_PUBLIC_KEY` у API, `approval-signer` и worker —
публичные ключи PS из бандла этапа 2. API и `approval-signer` читают из Vault
только ключ intent.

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
custody там не включён. Mainnet для TRON — `tron_mainnet`.

## Роли процессов

С P001 S5 у каждой роли свой процесс, свой Vault Proxy и своя AppRole. Ни один
процесс не держит одновременно ключи согласований и путь подписи транзакций.

| Процесс | `CRYPTO_WORKER_ROLE` | Proxy и политика | Что может |
|---|---|---|---|
| API (`metapus-app`) | — | `proxy-api.hcl`, `api-policy.hcl.template` | ключи согласований (на этапе 2 — только intent), запись секретов вебхуков |
| подписант согласований (`metapus-approval-signer`) | `approval-signer` | тот же Proxy API | подписывает intent и (до этапа 2) артефакты согласования, отправляет intent и адреса вывода в PS; без `tx/sign` |
| worker (`metapus-worker`) | `processing` (по умолчанию) | `proxy-test.hcl`, `worker-policy.hcl.template` | ключ авторизации, `tx/sign`, readiness, чтение секретов вебхуков; без ключей согласований и `wallets/derive` |
| пул кошельков (`metapus-wallet-pool`) | `wallet-pool` | `proxy-aml-control.hcl`, `aml-control-policy.hcl.template` | `wallets/derive` и custody; без Transit и `tx/sign` |

`deployments/vault-test/verify-role-acl.sh` проверяет каждую роль: на чужих
путях Vault отвечает 403. В compose
(`single-tenant-deployment/docker-compose.yml`) Proxy API подключается
переменной `VAULT_API_ADDR`, Proxy aml-control — `VAULT_AML_ADDR`. Worker не
делит сеть с API: Postgres доступен ему через отдельную сеть `worker-net`.
Тестовый стенд использует один Proxy для всех ролей.

**PostgreSQL.** Обработка платежей (`metapus-worker`, `WORKER_JOBS=configuration`)
и пул кошельков подключаются ролью `metapus_worker`. После каждой миграции
владелец таблиц применяет `deployments/postgres/worker-role-tenant.sql` в
каждой базе тенанта и `worker-role-meta.sql` в мета-базе. Роль:
- не читает `auth_*`, пользователей и API-ключи мерчантов, учётные данные
  автоматизации;
- только читает адреса вывода и возврата, токены, сети, мерчантов,
  RPC-эндпоинты, задания подписи и версии миграций;
- в заявках на вывод и выводах казначейства меняет только статус и
  settlement-колонки;
- у сетей и мерчантов меняет только `updated_at`: это право нужно, чтобы
  блокировать их строки (проведение держит строку сети, доставка вебхуков —
  строку мерчанта);
- в журнал событий только добавляет записи и читает их без колонки `changes`
  (в ней значения профилей безопасности);
- в мета-базе читает `tenants`, `checkout_domains` и версии миграций, пишет
  `public_checkout_refs` и не видит остального.

Задачи платформы — автоматизация, расписания, курсы, загрузка регистров,
чистка сессий и уведомлений, обслуживание всего outbox — читают
пользователей и учётные данные интеграций. Их выполняет отдельный процесс
`metapus-platform-worker` (`WORKER_JOBS=platform`) владельцем таблиц, без
сети к Vault. Без `WORKER_JOBS` (`all`) один процесс делает всё — так
работает локальная разработка.

Подписант согласований подключается своей ролью `metapus_approval_signer`
(`approval-signer-role-tenant.sql`, `approval-signer-role-meta.sql`). Она
читает то, из чего строится intent (кроме пользователей, ключей мерчантов и
учётных данных автоматизации), и пишет только:
- новые intent и согласования, а в intent — артефакты сервера политики;
- аренду, статус и ошибку заданий подписи, но не сами задания;
- в заявках на вывод и выводах казначейства — `status`, `approved_at` и
  `updated_at`;
- свои записи в `sys_worker_jobs`.
В мета-базе она читает только `tenants` и версии миграций.

На стенде обе роли создаёт однократный сервис `worker-db-role` профиля
`init` (`deployments/postgres/apply-worker-role.sh`) с паролями
`CRYPTO_WORKER_DB_PASSWORD` и `CRYPTO_APPROVAL_SIGNER_DB_PASSWORD`; без них
compose не запускается.

Проверки:
- `TestWorkerDatabaseRoleDeniesWhatTheWorkerMustNotTouch` и
  `TestApprovalSignerDatabaseRoleWritesOnlyApprovals` проверяют запреты и
  нужные права обеих ролей;
- интеграционные тесты пакета `crypto_worker` записывают каждый запрос,
  который отправил код процесса (или метод репозитория, который он
  вызывает), и после прогона планируют его `EXPLAIN (GENERIC_PLAN)` под
  ролью этого процесса: код подписанта (`approval_signing.go`) — под
  `metapus_approval_signer`, остальной — под `metapus_worker`. Запрос, на
  который у роли нет прав, роняет пакет.

## Worker policy и AppRole

Отрендерите `deployments/vault-test/worker-policy.hcl.template` (и так же
`api-policy.hcl.template`, `aml-control-policy.hcl.template`) отдельно для
каждого явно включённого tenant, затем объедините точные пути в одну policy.
Wildcard вместо tenant UUID запрещён.

Сохраните правило `auth/token/renew-self`. При
`token_no_default_policy=true` это единственное право, позволяющее Proxy
продлевать periodic token; дополнительных прав на подпись или config оно не
даёт.

```sh
vault policy write metapus-worker /secure/operator/metapus-worker.hcl

vault write auth/approle/role/metapus-worker \
  token_policies=metapus-worker \
  token_no_default_policy=true \
  token_type=service \
  token_period=10m \
  token_num_uses=0 \
  secret_id_ttl=5m \
  secret_id_num_uses=1 \
  secret_id_bound_cidrs=172.30.251.10/32 \
  token_bound_cidrs=172.30.251.10/32
```

Стандартная Compose network закрепляет Vault-facing адрес Proxy за
`172.30.251.10`. При изменении `VAULT_CONTROL_SUBNET` или
`VAULT_PROXY_CONTROL_IP` обновите обе CIDR-привязки на фактический egress-адрес
Proxy.

Сохраните RoleID как read-only файл:

```sh
mkdir -p ./vault-test/bootstrap
vault read -field=role_id auth/approle/role/metapus-worker/role-id > ./vault-test/bootstrap/role-id
chmod 0444 ./vault-test/bootstrap/role-id
```

Непосредственно перед стартом Proxy выпустите wrapping token с TTL 120 секунд,
содержащий одноразовый SecretID:

```sh
vault write -wrap-ttl=120s -format=json -f auth/approle/role/metapus-worker/secret-id \
  | jq -r '.wrap_info.token' > ./vault-test/bootstrap/wrapped-secret-id
chmod 0400 ./vault-test/bootstrap/wrapped-secret-id
```

На Windows не используйте стандартную запись Windows PowerShell 5 в UTF-16.
Надёжный вариант записи без BOM:

```powershell
$wrapped = (vault write -wrap-ttl=120s -format=json -f auth/approle/role/metapus-worker/secret-id | ConvertFrom-Json).wrap_info.token
$path = [IO.Path]::GetFullPath('.\vault-test\bootstrap\wrapped-secret-id')
[IO.File]::WriteAllText($path, $wrapped, (New-Object Text.UTF8Encoding($false)))
```

Каталог должен быть доступен на запись пользователю Vault внутри контейнера,
чтобы Proxy удалил `wrapped-secret-id` после чтения. На Linux VM после создания
обоих файлов:

```sh
sudo chown -R 100:1000 ./vault-test/bootstrap
sudo chmod 0700 ./vault-test/bootstrap
```

Перед заменой bootstrap-файла остановите Proxy. Иначе его повторные попытки с
использованным или повреждённым SecretID могут активировать user lockout для
RoleID.

Запустите Proxy и worker один раз:

```sh
docker compose --profile vault-test up -d vault-proxy metapus-worker
```

Proxy проверяет `creation_path` wrapping token на точное совпадение с
`auth/approle/role/metapus-worker/secret-id` и удаляет bootstrap-файл. После
потери процесса для перезапуска нужен новый wrapped SecretID. Поэтому service
имеет `restart: "no"` и не входит в бесконечный unauthenticated restart loop.

Проверьте удаление файла, forced-token режим, readiness и ACL:

```sh
sh ../deployments/vault-test/verify-proxy.sh \
  ./docker-compose.yml \
  "$TENANT_ID" \
  "transit/$TRANSIT_KEY/v1" \
  tron_nile
```

`verify-proxy.sh` предназначен для test Compose profile `vault-test`. Для
внешнего production Vault выполните эквивалентные forced-token, readiness,
tenant isolation, negative ACL и renewal checks средствами выбранной platform;
не подключайте production Vault к тестовому Compose profile ради запуска
скрипта.

Повторите проверку позже чем через один `token_period` — по умолчанию через 10
минут. В логах Proxy должны регулярно появляться успешные renewal-события, а
новый SecretID не должен требоваться.

## Preflight и запуск outbound

До включения исходящих операций tenant:

1. Прочитайте `tron/tenants/<tenant>/config/readiness` через Proxy без token.
2. Убедитесь, что активный Transit `kid` есть в keyring, approval keys и HD seed
   готовы, а сеть присутствует в `sweep_policy_networks`.
3. Проверьте Nile withdrawal, treasury withdrawal, sweep, exact retry и
   crash/retry.
4. Включите outbound только для явного tenant allowlist и расширяйте его после
   наблюдения.

Сбой Vault, Proxy или Transit обрабатывается fail-closed: операция остаётся в
`held`/retry, подпись и broadcast не создаются. Readiness выполняется до заказа
платных TRON resources.

Сценарии проверок собраны в [Nile acceptance](crypto-nile-acceptance.md).

## Эксплуатационные инварианты

- API и worker обращаются к Vault через Proxy без собственного `VAULT_TOKEN` и private signing keys. Proxy применяет AppRole token и его ACL, включая границы tenant и запрет чтения config для worker. Для periodic token нужно право `auth/token/renew-self`.
- Активный per-tenant Transit `kid` совпадает с keyring plugin. Точный повтор того же approval intent возвращает сохранённую подписанную транзакцию. Новый txID или authorization ID для уже использованного intent отклоняется.
- После неопределённого broadcast worker сначала ищет исходный txID, затем применяет recovery по сохранённым signed bytes. Неизвестный исход удерживает reservation.
- Мастер-ключи, approval keys и operator access отделены от PostgreSQL, worker, разработчиков и CI. Vault проверяет intent и allowlist вывода независимо от SQL. [Граница подписи](../crypto/crypto-processing-architecture.md#9-vault-и-подпись-транзакций)

## Диагностика

Для восстановления существующего локального disposable-стенда после выключения
компьютера используйте [PowerShell runbook](local-vault-recovery.md). Он не
пересоздаёт БД, не меняет ключи и не разворачивает новые образы.

| Симптом | Вероятная причина | Действие |
|---|---|---|
| Через несколько минут Proxy отвечает `403 invalid token` | В policy нет `auth/token/renew-self` | Добавить только `update` на renew-self, выпустить новый SecretID и проверить renewal дольше `token_period` |
| `invalid role or secret ID` | SecretID использован, истёк или RoleID заблокирован повторами | Остановить Proxy, проверить lockout, при необходимости выполнить operator-only unlock, затем выпустить новый wrapped SecretID |
| `non-printable characters` | Bootstrap-файл записан в UTF-16 или с BOM | Перезаписать UTF-8 без BOM |
| Vault сообщает о дублирующемся listener | Config передан и entry point, и аргументом | Оставить `command: ["server"]` |
| Raft не открывает `/vault/data` | Неверный owner/mode volume | Проверить UID/GID зафиксированного образа и права каталога |
| Readiness не видит `kid` | Transit version не добавлена в plugin keyring | Остановить outbound, обновить keyring operator token и повторить preflight |
| Sweep destination отклонён | Адрес не выведен этим tenant/сетью или отсутствует в allowlist | Вывести consolidation wallet через plugin и обновить policy operator role |

Если AppRole заблокирован, разблокировка выполняется только оператором:

```sh
vault write -f sys/locked-users/<approle-mount-accessor>/unlock/<role-id>
```

Не автоматизируйте unlock в deployment script: блокировка может указывать на
атаку или ошибочный bootstrap loop.

## Ротация authorization key

Ротация выполняется оператором при приостановленном outbound tenant:

1. Приостановите outbound.
2. Выполните `vault write -f transit/keys/<tenant-key>/rotate`.
3. Добавьте public key и `kid` новой версии в plugin keyring, сохранив старую.
4. Выполните readiness/preflight и возобновите tenant. Worker выберет
   максимальную Transit version.
5. После максимального TTL authorization/approval удалите старый `kid` из
   keyring.

Worker запрещено выдавать права на rotation/deletion, Transit config, TRON
config, HD seed, KV и wallet derivation.

## Перенос Vault на отдельную VM

1. Остановите outbound и создайте проверенный Raft snapshot.
2. Восстановите snapshot в независимо управляемом Vault и установите точный
   подписанный/зафиксированный binary TRON plugin.
3. Сохраните имена mounts и AppRole, Transit key names и versions/keyring,
   policies и sweep config.
4. Подключите приватную копию `proxy-external.example.hcl` с новым адресом/CA и
   выпустите новый wrapped SecretID.
5. Запустите только профиль `vault-proxy`.

Go-код и runtime-контракт worker при миграции не меняются.

Официальные материалы: [Vault Proxy API proxy](https://developer.hashicorp.com/vault/docs/agent-and-proxy/proxy/apiproxy), [AppRole auto-auth](https://developer.hashicorp.com/vault/docs/agent-and-proxy/autoauth/methods/approle), [Transit API](https://developer.hashicorp.com/vault/api-docs/secret/transit).
