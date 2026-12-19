## Сделано

Реализован срез 040 — доставка автоматизаций в Slack и Rocket.Chat.

- `internal/infrastructure/automation/delivery/` — адаптеры сообщений и файлов, безопасные HTTP-ошибки, ограниченное ожидание при 429, исправления SMTP.
- `internal/application/automation/engine.go` — модель `Message`, текст отчёта для чатов, HTML для email, пропуск отключённых получателей.
- `internal/domain/automations/` — валидация настроек пяти типов аккаунтов и `SettingsService`. Запись канала выполняется в транзакции с `FOR SHARE`.
- `internal/infrastructure/urlsafe/`, `internal/bootstrap/worker/` — адресная политика `AUTOMATION_INTERNAL_HOSTS` и регистрация адаптеров.
- HTTP API — удалена заглушка `/test`, обновлены метаданные, перегенерированы контракты.
- Фронтенд — единый `ConfigFields`, настройки всех пяти типов, проверка обязательных полей, сохранение исходных типов значений и `isActive`.
- Обновлены комментарии миграции и все три запрошенных документа в `docs/`.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| S1 | `delivery` · `TestSlackPostsMessage` | Путь, Bearer-токен, точное JSON-тело и экранирование `&`, `<`, `>`. |
| S2 | `delivery` · `TestSlackReportsAPIErrors` | `ok:false`, некорректный JSON, HTTP 500, удаление токена из ошибки. |
| S3 | `delivery` · `TestSlackUploadsFiles` | Порядок загрузки двух файлов, form-urlencoded и `length`, точные байты, отсутствие Authorization на upload URL, единое подтверждение, экранирование подписи. Проверены отказы обоих API-методов, сбой второй загрузки, redirect, HTTP и частный адрес. |
| R1 | `delivery` · `TestRocketChatPostsMessage` | Подкаталог и завершающий `/`, оба заголовка, точный JSON. Ошибки при 200, 400, 500 и некорректном JSON, ограничение текста ответа и удаление токена. |
| R2 | `delivery` · `TestRocketChatUploadsFile` | MIME-тип, имя и байты файлов, загрузка обоих до подтверждения, экранирование ID, `msg` первого файла и `{}` второго. При сбое второй загрузки подтверждений нет. |
| R3 | `delivery` · `TestRocketChatDoesNotFollowRedirects` | HTTP 307 завершает доставку ошибкой. HTTP, localhost и частный IP отвергаются до обращения к клиенту. |
| H1 | `delivery` · `TestTransportErrorsHideSecrets` | Для Telegram, включая файл, Webhook, Slack и Rocket.Chat проверены сбой соединения, перевод строки в токене и сохранение `errors.Is`. |
| H2 | `delivery` · `TestRateLimitWaitIsBounded` | Все предусмотренные источники срока ожидания, повтор исходного тела, пределы 10 и 20 секунд, три попытки, общий бюджет нескольких файлов и отмена контекста. |
| E1 | `application/automation` · `TestReportMessage`, `delivery` · `TestEmailSendsHTMLReport` | Название, период, строки и шаблон в `Text`. HTML и тема письма, MIME-вложение, прежнее поведение обычных писем, текст для пользователя, роли и журнала. Повтор из журнала без файла. |
| E2 | `application/automation` · `TestInactiveChannelsAreSkipped` | Отдельно отключённый канал и аккаунт. Пропуск адаптера и обновления счётчиков, запись `skipped` с причиной, доставка второму подписчику и пропуск при replay. |
| N1 | `urlsafe` · `TestInternalHosts`, `bootstrap/worker` · `TestInternalHostsConfiguration` | Точное совпадение имени и порта, запрет поддомена и HTTP, проверка IPv4 и IPv6, запрет loopback и metadata даже из списка, ошибочная конфигурация запуска, сохранение публичной политики. |
| V1 | `domain/automations` · `TestAccountSettingsValidation`, `http/v1` · `TestAutomationSettings` | Все пять типов, ошибки полей и отсутствие изменений в БД, удалённый и несуществующий аккаунты, перенос канала, числовой `chat_id`, пять типов метаданных, 404 для `/test`. Дополнительно проверены optimistic locking и удержание `FOR SHARE` при создании и изменении канала. |
| M1 | `delivery` · `TestEmailRecipients` | Строка с двумя адресами и массивы дают одинаковых получателей. Числовой и строковый SMTP-порт дают 465. |
| F1 | `frontend/tests/automation-accounts.spec.ts` · три сценария | Создание Slack, Rocket.Chat и SMTP, обязательные поля и фокус, пустой Parse Mode, сохранение отключённого аккаунта и незнакомых значений, создание и изменение каналов. **Тесты написаны, браузерный прогон заблокирован.** |
| F2 | `frontend/tests/unit/automation-helpers.spec.ts` · `all account types specify credentials and required destinations` | Для каждого из пяти типов проверены подпись секрета и обязательное поле назначения. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — успешно.
- `go test -short ./internal/architecture/...` — успешно.
- `go test -short` по всем пяти группам пакетов из спецификации — успешно.
- `golangci-lint run` по пакетам спецификации — 0 замечаний.
- `go run ./cmd/http-contracts -check` — успешно для четырёх конфигураций.
- `go test -tags integration -p=1 -count=1 -v -run TestAutomationSettings ./internal/infrastructure/http/v1/` с указанным DSN — успешно.
- `cd frontend && npx tsc --noEmit && npm run lint` — успешно.
- Playwright unit-тесты `automation-helpers.spec.ts` и `configuration-boundary.spec.ts` — 5 успешно.
- `go test -race` для delivery, application/automation и urlsafe — успешно.
- `SKIP_FRONTEND_BUILD=1 make check-configurations` — успешно для всех четырёх конфигураций.
- `git diff --check` — успешно.

Дополнительный полный `golangci-lint run ./...` сообщил о двух существующих ошибках `unused` в [auto_hierarchy_test.go](internal/infrastructure/http/v1/auto_hierarchy_test.go:176).

## Отступления

- **F1 остаётся неподтверждённым браузерным прогоном.** Chromium завершился при запуске с ошибкой macOS `MachPort permission denied`. Запросы разрешения на запуск вне песочницы вернули `approval request failed`. Дополнительный unit-тест сохранения и очистки полей прошёл успешно.
- Корневой `docker-compose.yml` содержит только PostgreSQL. Переменная окружения добавлена в `single-tenant-deployment/docker-compose.yml`, где определён воркер.
- Существующие замечания полного Go-линтера находятся за пределами среза 040.

## Вопросы к архитекторам

Нет.