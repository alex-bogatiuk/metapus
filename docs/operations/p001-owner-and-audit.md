# Домены владельца и аудита (P001)

> **TL;DR:** passkey регистрируются и управляющие вызовы подписываются на
> статических страницах отдельного домена безопасности (D_owner); аудит Vault
> пишется в WORM отдельного аккаунта (D_audit), где независимый алертер сам
> считает подписанные выводы и ловит тишину.
>
> **Тип:** How-To
>
> **Аудитория:** владелец бизнеса, оператор Vault, Security
>
> **Связанные:** [Vault TRON production](vault-tron-production.md),
> [Vault EVM](vault-evm-sepolia.md), план `.agents/consensus/plans/P001-approval-signing-boundary/plan.md`

---

## Что делают люди

Эти шаги не автоматизированы:
- **Домен безопасности.** Отдельный от основного домена компании: регистратор,
  DNS-зона, DNSSEC и CAA — только у владельца. У DevOps приложения и
  администратора PS доступа нет.
- **Аккаунт D_audit.** Отдельный минимальный облачный аккаунт владельца, WORM
  (Object Lock в режиме Compliance). Записывать в него может только Vault
  (поток аудита) и журнал PS; IAM проверяется так: ни одна роль D_app и D_ps
  не имеет `Put` в бакет, а их попытка записи отклоняется.
- **Телефоны.** Выделенные телефоны владельца и согласующих с отдельными
  учётными записями Apple ID или Google, не используемыми на рабочих станциях.

## Страницы D_owner

Код — `deployments/d-owner/`. Страницы статические, без сервера и сетевых
запросов: CSP запрещает `connect-src`, фреймы и сторонние ресурсы.

```sh
deployments/d-owner/build.sh <домен-безопасности> out/
```

Скрипт подставляет RP ID и печатает SHA-256 каждого файла. Сборка
воспроизводима: любой может пересобрать её из репозитория и сравнить
манифест с тем, что отдаёт сервер. `out/nginx.conf` отдаёт
`enroll.<домен>` и `control.<домен>` с `X-Frame-Options: DENY` и
`frame-ancestors 'none'`.

- **`enroll.<домен>`** создаёт passkey P-256 с обязательной проверкой
  пользователя и показывает JSON: `approver_id`, `credential_id`,
  `public_key`. Его передают владельцу напрямую. Он входит в бандл политики
  (`control.approvers` или `control.owner_control_keys`).
- **`control.<домен>`** подписывает управляющий вызов. В черновик вносят
  `plugin`, `tenant_id`, `epoch` и `nonce` из readiness плагина, `action` и
  `params`. Страница показывает действие и параметры, добавляет
  `issued_at`/`expires_at` (10 мин) и дописывает assertion в черновик. Каждый
  подписант открывает страницу со своего телефона, оператор отправляет
  готовый черновик в плагин узкой ролью.

`deployments/d-owner/site/webauthn.test.mjs` проверяет, что страница считает
дайджест параметров и challenge так же, как плагин (`node --test`).

## Узкая роль управления плагином

`deployments/vault-test/owner-control-policy.hcl.template`: readiness,
`config/policy-bundle`, `control/*` и `security/events` обоих mount. Нет
Transit, `tx/sign`, AppRole и `sys`. Плагин всё равно проверяет каждый вызов:
assertion людей или подпись офлайн-ключа.

## Аудит Vault

`deployments/d-audit/vault-audit.sh` включает два audit device — в WORM
D_audit и в журнал PS — и задаёт на mount `tron` и `evm`
`audit-non-hmac-response-keys` для несекретных полей ответа `tx/sign`.

Vault отклоняет запрос, если его не записал ни один audit device. Проверено на
`hashicorp/vault` с двумя socket device: при одном недоступном подпись
проходит, при обоих Transit отвечает `500`.

## Алертер D_audit

Код — `deployments/d-audit/alerter` (отдельный Go-модуль, только стандартная
библиотека).

```sh
tail -F /audit/vault-audit.log | alerter -config thresholds.json \
  -ps-journal /audit/ps-journal.log -channel <webhook 1> -channel <webhook 2>
```

| Событие | Тревога |
|---|---|
| загрузка бандла, `switch-ps-standby`, `override`, `cancel-pending-policy` | P1 |
| `reconcile-and-unpause` | P1; P2 внутри окна обслуживания, заранее объявленного в `maintenance` |
| `control/pause` | P2 |
| выводы тенанта за час или сутки выше порога | P2, порог — max(база, 1,2 × p95 истории) |
| тишина аудита Vault или журнала PS дольше 3 мин | P1 |

Алертер считает только `withdrawal`, `treasury_withdrawal` и
`treasury_receipt_refund`, без `reused` и поколений больше первого, и
дедуплицирует по паре (`intent_digest`, `basis_id`), как плагины. Две строки
одного AML-вывода — два вывода. Каждая тревога уходит во все каналы; нужны
минимум два вне почтового провайдера PS.

`thresholds.json`:

```json
{
  "default_thresholds": {"hour_usd_cents": 250000, "day_usd_cents": 1500000},
  "tenants": {"<tenant-id>": {"hour_usd_cents": 300000, "day_usd_cents": 2000000}},
  "maintenance": [{"tenant": "<tenant-id>", "from": "2026-12-05T09:00:00Z", "to": "2026-12-05T11:00:00Z"}]
}
```
