# Ревью Lead, цикл 1

Прочитано целиком: `webhook.go`, `webhook_token.go`, `automation_webhook.go`, `webhook_outbox.go`, `deliverInternal`, `evaluateRules`, `HandleWebhook`, `DeliverReplay`, `sanitizeIntegralNumber`, `rate_limit.go`, методы репозитория, `launchAutomationRelays`, страницы правила, `useCatalogForm`, все новые тесты. Матрица критериев сверена с тестами: утверждения соответствуют заявленному.

## Проверено опытом
- `sanitizeIntegralNumber` против прежнего разбора через `big.Rat`: 3 000 000 случайных литералов (границы int64, дроби, экспоненты до ±400), расхождений 0.
- Падение e2e в первом прогоне: `Desktop Chrome` даёт user agent Windows, Monaco ждёт `Ctrl+A`. Ошибка теста, исправлена.

## Проверено чтением
- Выпуск токена не проходит через `CommandIdempotency`, поэтому ответ с токеном не попадает в `sys_idempotency`.
- Повтор из истории работает только для каналов, в `deliverInternal` чужой текст этим путём не попадает.
- `CheckActive` нужен: пул приостановленного тенанта остаётся в кэше, и `BindTenant` его отдаёт.
- Непокрытые строки — ветви ошибок и запуск воркера; `launchAutomationRelays` проверен отдельно.

## Замечания
- **L1, minor.** `[id]/page.tsx`, `save`: показанный токен убирается до `handleSave`. Если поле не прошло проверку, правило не сохраняется, а единственный показ токена потерян. Нужен новый выпуск.
