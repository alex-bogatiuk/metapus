# 040 — ревью, цикл 1

Gates: зелёные (`gates-r1.log`) · Интеграционные: зелёные · E2E: зелёные · Покрытие: `coverage-r1.txt` · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Neon: `neon-review-1.json`

## Матрица критериев
S1–S3, R1–R3, H1, E1, E2, M1, F1, F2 — доказаны. H2 — частично (N5). N1 — не доказан: есть обход (N1, N2). V1 — числовой `chat_id` принимается, но файл в такой чат не уходит (N3).

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | neon | blocker | pre_existing | `urlsafe/validate.go` | Адрес IPv6 с зоной (`%25lo0`) обходит проверку IP: `net.ParseIP` даёт nil, цикл делает `continue` | **Принято.** Опыт: `https://[::1%25lo0]:8443/` → resolved, `net.Dial` к `::1%lo0` соединился; так же `::ffff:127.0.0.1%lo0`; `fe80::1`, `::ffff:169.254.169.254`, `::ffff:10.0.0.1` с зоной проходят проверку. `ValidatePublicURL` тоже пропускает: затронуты вебхуки мерчантов крипто |
| N2 | neon | major | executor_error | `urlsafe/validate.go` | `fd00:ec2::254` для хоста из списка; точка в конце имени; канонизация литерала | **Принято**, воспроизведено |
| N3 | neon | major | pre_existing | `delivery.go:150` | Числовой `chat_id` из JSONB уходит в форму как `-1.00123456789e+12` | **Принято**, воспроизведено |
| N4 | neon | minor | — | `http.go` | Таймаут клиента пишется как «transport failure» | **Отклонено.** Опыт: `http.Client{Timeout: 50ms}` → `errors.Is(err, context.DeadlineExceeded)` = true, текст `Get: context deadline exceeded` |
| N5 | neon | minor | executor_error | `http_test.go` | Предел 10 секунд для даты и `X-RateLimit-Reset` не проверен | **Принято** |
| L1 | lead | minor | pre_existing | `automation-helpers.ts:113` | Поле «HTTP Method» ничего не меняет | **Принято** |
| L2 | lead | nit | executor_error | `channels-tab.tsx` | Пропал заголовок блока | Записано без доработки |
| L3 | lead | major | pre_existing | `urlsafe/validate.go` | IPv4 внутри IPv6 не раскрывается: NAT64 `64:ff9b::a9fe:a9fe`, 6to4, IPv4-совместимые, `fec0::/10` нет в запрещённых | **Принято** вместе с N1 |

## Итог
На доработку: N1, N2, N3, N5, L1, L3 · Записано без доработки: L2 · Статус: rework
