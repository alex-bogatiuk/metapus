# 040 — доработка по ревью, цикл 2

## Сделано

| Замечание | Исправление | Подтверждающий тест |
|---|---|---|
| N1, blocker | Единый разбор IP через `netip.ParseAddr`, отказ при наличии зоны или некорректном DNS-ответе, `Unmap()` и канонический `ResolvedIP`. Валидация настроек отвергает scoped URL. | `TestScopedAndMappedIPRejection`, `TestResolverAnswersFailClosed`, `TestAccountSettingsValidation` |
| L3 | Проверка вложенного IPv4 в NAT64. Все пять указанных IPv6-диапазонов запрещены, включая явно разрешённые хосты. | `TestIPv6EmbeddedIPv4Policy`, `TestIPv6ResolverPolicy` |
| N2 | Запрет `fd00:ec2::254`, нормализация завершающей точки DNS-имени и канонизация ключей IP-литералов. | `TestInternalHostCanonicalization`, `TestIPv6EmbeddedIPv4Policy`, `TestIPv6ResolverPolicy` |
| N3 | Числовые `chat_id` в multipart передаются без экспоненты. Строковые значения сохраняются. | `TestTelegramDocumentChatID`, `TestAutomationSettings` |
| N5 | Добавлены случаи ожидания 11 секунд для HTTP-даты и `X-RateLimit-Reset`. | `TestRateLimitWaitIsBounded/too_long_date`, `TestRateLimitWaitIsBounded/too_long_rocket_reset` |
| L1 | Удалено поле `method` из настроек Webhook. | `automation-helpers.spec.ts` — список полей Webhook точно равен `["url"]`. |

В `docs/sdk/CHANGELOG.md` добавлена строка в раздел 10.0.0.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| S1 | `delivery` · `TestSlackPostsMessage` | Путь, токен, точное JSON-тело, экранирование. |
| S2 | `delivery` · `TestSlackReportsAPIErrors` | Отказы API, некорректный JSON, HTTP 500, удаление токена из ошибки. |
| S3 | `delivery` · `TestSlackUploadsFiles` | Порядок загрузки двух файлов, длина и байты, единое подтверждение, экранирование, отказы API, сбой загрузки, redirect и запрет небезопасных адресов. |
| R1 | `delivery` · `TestRocketChatPostsMessage` | Подкаталог, завершающий `/`, заголовки, точное тело, ошибки API и ограничение текста ошибки. |
| R2 | `delivery` · `TestRocketChatUploadsFile` | MIME-тип, байты, загрузка обоих файлов до подтверждения, экранирование ID, подпись первого файла, отказ при сбое второй загрузки. |
| R3 | `delivery` · `TestRocketChatDoesNotFollowRedirects` | Запрет redirect, HTTP, localhost и частных адресов. |
| H1 | `delivery` · `TestTransportErrorsHideSecrets` | Сбой соединения, перевод строки в токене и сохранение `errors.Is` для всех предусмотренных адаптеров. |
| H2 | `delivery` · `TestRateLimitWaitIsBounded` | Все источники срока 429, повтор тела, лимиты попыток и ожидания, отмена контекста. Добавленные случаи через 11 секунд дают ошибку без ожидания. |
| E1 | `application/automation` · `TestReportMessage`; `delivery` · `TestEmailSendsHTMLReport` | Текст отчёта, HTML и тема email, вложение, прежние настройки обычных писем, текст пользователя, роли и журнала. |
| E2 | `application/automation` · `TestInactiveChannelsAreSkipped` | Отдельно отключённые канал и аккаунт, пропуск доставки и статистики, причина, доставка второму подписчику, пропуск replay. |
| N1 | `urlsafe` · `TestInternalHosts`, `TestScopedAndMappedIPRejection`, `TestIPv6EmbeddedIPv4Policy`, `TestIPv6ResolverPolicy`, `TestInternalHostCanonicalization`, `TestResolverAnswersFailClosed`; `bootstrap/worker` · `TestInternalHostsConfiguration` | Все указанные scoped-адреса и mapped loopback отклоняются тремя публичными точками входа, включая принудительный allowlist. Проверены некорректные ответы DNS, все запрещённые диапазоны, metadata, NAT64, публичный IPv6, RFC1918/ULA, нормализация имени и порта, канонический IP. |
| V1 | `domain/automations` · `TestAccountSettingsValidation`; `http/v1` · `TestAutomationSettings`; `delivery` · `TestTelegramDocumentChatID` | Валидация пяти типов, включая scoped URL, отказ записи без изменения БД, блокировка аккаунта, версии, пять типов метаданных и 404 для `/test`. Числовой `-1001234567890` принят через API, прочитан из JSONB и корректно сериализован в multipart. Проверены `float64`, `int`, `int64`, `json.Number`, строковый ID и имя чата. |
| M1 | `delivery` · `TestEmailRecipients` | Строковые и массивные адресаты, числовой и строковый SMTP-порт. |
| F1 | `frontend/tests/automation-accounts.spec.ts` · три сценария | Создание и редактирование аккаунтов и каналов, обязательные поля, очистка и сохранение настроек. Три теста прошли в цикле 1 согласно `gates-r1.log`. Повторный браузерный прогон заблокирован окружением. |
| F2 | `frontend/tests/unit/automation-helpers.spec.ts` · `all account types specify credentials and required destinations` | Все пять типов имеют подпись секрета и обязательное назначение. У Webhook единственное поле — `url`. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — успешно.
- `go test -short ./internal/architecture/...` — успешно.
- Go-тесты всех пакетов из спецификации — успешно.
- `golangci-lint run` для automation, automations и urlsafe — 0 замечаний.
- `go run ./cmd/http-contracts -check` — успешно.
- Интеграционный `TestAutomationSettings` с указанным PostgreSQL DSN — успешно.
- Race-тесты urlsafe, delivery и automations — успешно.
- `npx tsc --noEmit && npm run lint` — успешно.
- Playwright unit-тесты метаданных и архитектурных границ — 5 прошли.
- `SKIP_FRONTEND_BUILD=1 make check-configurations` — успешно.
- `git diff --check` — успешно.

## Отступления

- По реализации принятых замечаний — нет.
- Повторный E2E-прогон заблокирован ошибкой запуска Chromium `MachPort permission denied`. Запрос запуска вне песочницы вернул `approval request failed`. Регрессия L1 подтверждена unit-тестом.
- Запись в `.agents/consensus/tasks/040-chat-channels/sol-r2.md` заблокирована песочницей. Запрос разрешения также вернул `approval request failed`. Полная копия отчёта сохранена в [sol-r2.md](/private/tmp/metapus-sol-r2.vLZa0M/sol-r2.md).

## Вопросы к архитекторам

Нет.