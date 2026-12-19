# 041 — Входящий webhook как триггер автоматизации (заготовка Lead)

> Оформляется в `spec.md` после приёмки 040. Решение пользователя: «Реализовать».

## Факты
- `incoming_webhook` принят доменом и показан в `automation-meta`, приёма запросов нет, форма правила его не предлагает.
- `ListActiveByEvent` не смотрит на `trigger_type` (`automation_rule_repo.go:114–125`): правило `incoming_webhook` с `event_type = posted` сработает на проведение любого документа.
- `sys_outbox` секционирован, уникальность `id` не защищает от дублей; повтор закрывает `sys_idempotency`. `middleware.WithCommandScope` (`idempotency.go:286–296`) позволяет задать владельца ключа без пользователя.
- PostgreSQL отвергает тело с `\u0000` (SQLSTATE 22P05) и с `1e400000` (22003); вложенность 9000 принимает. Проверено на `:55432`. Без обработки это 500.
- Журнал запросов пишет путь: секрет в URL попадёт в логи.

## Решения
- Адрес на правило: `POST /api/v1/hooks/automations/:tenantId/:ruleId`, вне `TenantDB` и `Auth`; `RateLimit` по IP — до обращения к метабазе; тенант привязывает `BindTenant`.
- Секрет: 32 случайных байта, выдаёт сервер, показывается один раз; в БД только SHA-256 (`webhook_token_hash` в `sys_automation_rules`). Передаётся в `Authorization: Bearer`. Сравнение постоянного времени.
- Неизвестный тенант, правило, тип триггера, неверный или не выданный токен — одинаковый 401. Верный токен у выключенного правила — 409.
- `POST /system/automation-rules/:id/webhook-token` (step-up) выдаёт и заменяет токен. Смена типа триггера стирает хеш.
- Тело — JSON-объект до 256 КиБ. Приём: строка в `sys_outbox` (`aggregate_type = automation_webhook`, `aggregate_id` = правило) и 202; доставка — воркером. `Idempotency-Key` необязателен.
- Воркер: одно правило по ID, повторная проверка активности и типа, затем общий с `Evaluate` путь: cooldown → CEL → шаблон → доставка. Тело доступно как `doc`.
- Нормализация: `event_type = incoming_webhook`, `target_entities` пусто. `ListActiveByEvent` ограничивается `entity_event` и `business_event`.

## Вопросы к Neon
- HMAC-подпись тела против токена; отправители, которые не умеют заголовки.
- `generate_report` по webhook: поддержать или запретить при записи.
