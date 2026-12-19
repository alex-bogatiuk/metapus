Доработка по ревью цикла 1 задачи `.agents/consensus/tasks/040-chat-channels` (сводка — `review-r1.md`, подробности — `neon-review-1.json`). Другое не трогай.

1. (N1, blocker) `internal/infrastructure/urlsafe/validate.go`. Разбор адреса — одна функция на `netip.ParseAddr` для литерала в URL и для каждого ответа DNS, в `resolveURL` и в `assertPublicHost`. Ошибка разбора ответа DNS или непустая зона — отказ, а не `continue`. Литерал с зоной отвергается до обращения к `LookupHost`. Перед проверкой — `Unmap()`; `ResolvedIP` — проверенная каноническая строка. `httpsURL` в `internal/domain/automations/settings_validation.go` отвергает хост с зоной.
   Тесты в `TestInternalHosts` или рядом, для `ResolvePublicURLContext`, `ResolveAutomationURLContext` (пустой список и список с этим хостом) и `ValidatePublicURL`: `https://[::1%25lo0]/`, `https://[fe80::1%25eth0]/`, `https://[::ffff:169.254.169.254%25eth0]/`, `https://[::ffff:10.0.0.1%25eth0]/`, `https://[::ffff:127.0.0.1]/` — ошибка.
2. (L3) Адреса IPv6, несущие IPv4: у `64:ff9b::/96` (NAT64) проверять вложенный IPv4 той же политикой; `64:ff9b:1::/48`, `2002::/16`, `2001::/32`, `::/96`, `fec0::/10` — запрещены. Для хоста из списка исключение по-прежнему только для RFC1918 и ULA, записанных прямо (или как `::ffff:`). Тест: `[64:ff9b::a9fe:a9fe]`, `[64:ff9b::a00:1]` — ошибка, `[64:ff9b::101:101]` — проходит, по одному адресу из каждого запрещённого диапазона — ошибка, публичный `[2606:4700:4700::1111]` — проходит.
3. (N2) `fd00:ec2::254` запрещён и для хоста из списка. Точка в конце имени снимается до проверки имён и сравнения со списком (`metadata.google.internal.`, `localhost.`, `chat.internal.`). Литералы IP в ключе списка канонизируются: `[fd00:0::1]` и `[fd00::1]` — один ключ. Тесты на каждый случай.
4. (N3) `TelegramAdapter.sendDocument`: числовой `chat_id` пишется в форму целым числом без экспоненты (`float64`, `int`, `int64`, `json.Number`), строка — как есть. Тест: `float64(-1001234567890)` с вложением → поле формы `-1001234567890`.
5. (N5) `TestRateLimitWaitIsBounded`: `Retry-After` датой через 11 секунд и `X-RateLimit-Reset` через 11 секунд → ошибка без ожидания.
6. (L1) `frontend/lib/automation-helpers.ts`: удалить поле `method` у канала webhook. Адаптер всегда шлёт POST.
7. Если меняется видимое поведение `urlsafe` в `pkg/sdk/urlsafe` (более строгая проверка) — одна строка в `docs/sdk/CHANGELOG.md`, раздел 10.0.0.

N4 отклонено: таймаут клиента уже распознаётся как `context.DeadlineExceeded`.

Отчёт — `sol-r2.md`.
