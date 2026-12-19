# 040 — обсуждение

## Черновик Lead
Опыты до раунда 1: сетевой сбой `http.Client` кладёт адрес с токеном Telegram в текст ошибки (воспроизведено программой в scratch); Radix `SelectItem` бросает исключение на пустом значении (`dist/index.mjs:825`). Протоколы Slack и Rocket.Chat сверены с docs.slack.dev и docs.rocket.chat 2026-12-19.


## Раунд 1 — Neon (`neon-design-1.json`, agree_with_changes)

| # | Важность | Суть | Решение Lead |
|---|---|---|---|
| N1 | major | Список внутренних хостов от оператора процесса | **Принято, сужено:** точные имена `host[:port]` без CIDR — диапазон открыл бы администратору тенанта всю сеть; loopback и link-local запрещены всегда; HTTPS обязателен. Для Rocket.Chat и Webhook автоматизаций, вебхуки мерчантов не затронуты |
| N2 | major | 429: `X-RateLimit-Reset`, тело повтора, бюджет, `sendDocument` | **Принято.** 10 секунд за раз, 20 за `Deliver`; лимит запуска планировщика 2 минуты проверен (`scheduler.go:226`) |
| N3 | major | `Message{Subject,Text,HTML}` вместо `EmailPayload`; HTML уходит как `text/plain` | **Принято.** Проверено: `content_type` по умолчанию `text/plain` (`delivery.go:396–400`). Без multipart/alternative |
| N4 | major | Тип файла, экранирование `initial_comment`, порядок загрузки, `NewRequestWithContext` | **Принято.** Утечка воспроизведена: `parse "https://api.telegram.org/bot123:SECRET\n/sendMessage": net/url: invalid control character in URL` |
| N5 | major | Мягкое удаление обходит внешний ключ; краевые случаи проверок; `internal_notification` в метаданных | **Принято.** `AutomationAccountRepo.Delete` — `UPDATE deletion_mark`. Правило вынесено в доменный сервис |
| N6 | major | Заглушка `/test`; флаг «Активен» | **Принято.** Заглушка удаляется (вызовов нет), настоящая проверка — не в срезе. Пропуск отключённых каналов внесён в срез: правка мала, а форма аккаунта начинает хранить `isActive:false` |
| N7 | minor | Повтор из журнала без файла; права и 2FA Rocket.Chat | **Принято**, документация |
| N8 | minor | F1: типы незнакомых ключей, очистка, обязательные поля канала | **Принято** |

## Решение
Несогласованных `blocker`/`major` нет, второй раунд не нужен. `spec.md` — agreed.
