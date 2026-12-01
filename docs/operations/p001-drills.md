# Учения P001

> **TL;DR:** шесть учений, которые проверяют восстановление и отзыв ключей
> после внедрения P001. Учения проводят люди; каждое записывается в D_audit,
> время восстановления (RTO) измеряется и сравнивается с планом.
>
> **Тип:** Runbook
>
> **Аудитория:** владелец бизнеса, согласующие, оператор Vault, администратор PS
>
> **Связанные:** [домены владельца и аудита](p001-owner-and-audit.md),
> [Vault TRON production](vault-tron-production.md)

---

## Общие правила

- Учения — только на тестовом стенде или в рабочие часы, когда доступны оба
  согласующих и владелец.
- Перед учением в PS объявляется окно обслуживания: в нём
  `reconcile-and-unpause` даёт P2, а не P1.
- В протокол учения входят: время начала и конца, кто подписывал, хэши
  загруженных бандлов, события алертера D_audit. Протокол кладётся в WORM D_audit.
- Учение не прошло, если кража или подпись оказались возможны там, где
  ожидался отказ, либо RTO превысил план.

| Учение | План RTO |
|---|---|
| Restore Vault и сверка | время restore + 10 мин |
| Потеря телефона | < 5 мин до отзыва |
| Смена согласующего | отзыв сразу; новый ключ — через 72 ч |
| Компрометация PS | ≤ 30 мин до подписи резервным комплектом |
| Ослабляющий бандл и отмена | отмена до активации |
| Плановые работы с Vault | ≤ 10 мин после старта |

## 1. Restore Vault и сверка

Проверяет: после отката снимка Vault нельзя повторить исполненный пакет,
строку AML v2 или assertion (I8).

1. До учения подпишите на стенде вывод и строку AML v2 и сохраните их пакеты.
2. Восстановите снимок Raft, сделанный до этих подписей, и сделайте unseal.
3. Проверьте: readiness показывает `armed: false`, `tx/sign` отвечает
   «signer disarmed».
4. Соберите сверку из WORM D_audit и сети: consumed intents, строки,
   `authorization_id`, окна, отзывы, факт переключения PS, минимальная ревизия
   бандла.
5. Два человека подписывают `control/reconcile-and-unpause` на
   `control.<домен>` с текущими `control_epoch` и `control_nonce`.
6. Повторите сохранённые пакеты. Ожидается отказ «already consumed».
7. Повторите assertion первой попытки. Ожидается отказ по challenge.

Автоматическая проверка того же: `TestReplayAfterRestoreIsRejected`,
`TestAssertionReplayAfterRollbackIsRejected` (плагин TRON).

## 2. Потеря телефона

1. Согласующий A объявляет, что основной телефон утерян.
2. С резервного телефона A (или со своего телефона B) подписывается
   `control/override` `revoke_credential` для `credential_id` утерянного.
3. Проверьте: assertion утерянного телефона отклоняется («credential is
   revoked»), резервный работает.
4. Новый основной телефон регистрируется через `enroll.<домен>` и приходит
   следующим бандлом.

Проверки: `TestOneApproverCannotLowerLimitsOrRevokeAnotherLastKey`,
`TestAdminApprovalNeedsApproverPasskeysAndDifferentPeople/revoked_phone`.

## 3. Смена согласующего

1. Ключи уходящего B отзываются перекрытием. Последний ключ отзывает
   согласующий A вместе со вторым человеком или владелец.
2. Пока активных согласующих меньше двух, вторую подпись уровня 3 даёт
   `owner_control_key`. На уровне 2 он отклоняется.
3. Новый согласующий C регистрирует passkey. Бандл с C вступает в силу через
   72 ч, после чего ключ владельца на уровне 3 снова отклоняется.

Проверка: последний подтест `TestAdminApprovalNeedsApproverPasskeysAndDifferentPeople`.

## 4. Компрометация PS

1. Отзовите lease и AppRole основного `vault-proxy-policy` или заблокируйте
   его CIDR.
2. Плагин перекрытием отзывает ключи PS (`revoke_ps_keys`): выводы встают.
3. Во время учения PS (атакующий) шлёт `control/pause` каждые несколько
   секунд.
4. Два согласующих и владелец подписывают `control/switch-ps-standby`.
   Ожидается: переключение проходит, несмотря на паузы; второе переключение в
   той же ревизии отклоняется.
5. Резервный PS восстанавливает БД из последней чистой точки WORM и
   начинает подписывать резервным комплектом.

Проверка: `TestPauseSpamDoesNotBlockStandbySwitch`.

## 5. Ослабляющий бандл и его отмена

1. Владелец подписывает бандл с повышенными окнами и загружает его.
2. Ожидается: readiness публикует `pending_policy`, D_audit и PS дают P1.
3. Согласующий отменяет его через `control/cancel-pending-policy`
   (`approve.<домен>` или `control.<домен>`).
4. Проверьте: перевод системных часов Vault вперёд во время простоя не
   приближает активацию.

Проверки: `TestPolicyBundleWaitsSeventyTwoHoursOfUptime`, `TestCancelPendingNeedsApproverAssertion`.

## 6. Плановые работы с Vault

1. Объявите окно обслуживания в PS.
2. Перезапустите Vault или плагин в рабочие часы.
3. Проверьте: подпись остановлена до сверки, сверка проходит за ≤ 10 мин,
   алертер даёт P2, а не P1.
4. Контроль часов: если часы хоста отстают от последнего сохранённого времени
   больше чем на 30 с, подпись остаётся остановленной до сверки.

Проверка: `TestClockGuardPausesOnJumpAndBehindClock`.

## Атаки при приёмке

| Атака | Где проверяется |
|---|---|
| memo 500 КБ, лишние поля TRON | `TestStrictRawRejectsMemoScriptsAndUnknownFields` |
| адрес-двойник при подтверждении | `metapus-policy-server/internal/addresses`, `TestConfirmationRejectsTwinAddress` |
| артефакт с `issued_at` в будущем | `TestArtifactsIssuedInFutureOrOverMaxLifetimeAreRejected` |
| перевод без решения PS | `metapus-policy-server/internal/observer`, `TestTransferWithoutDecisionPausesTenant` |
| оба audit device недоступны | проверено на `hashicorp/vault`, см. [домены владельца и аудита](p001-owner-and-audit.md) |
| роль Vault на чужом пути | `deployments/vault-test/verify-role-acl.sh` |
| worker пишет в чужие таблицы | `TestWorkerDatabaseRoleDeniesWhatTheWorkerMustNotTouch` |
