# 040 — Доставка автоматизаций в Slack и Rocket.Chat

> План: сводный аудит ядра №1, «Требуют продуктового решения» · Решение пользователя: «Реализовать» · Статус: agreed (раунд 1)

## Зачем
Типы аккаунта `slack` и `rocketchat` приняты доменом (`internal/domain/automations/account.go:18–19`), типами и Zod-схемой фронта, но адаптеров для них нет: воркер ответит `no adapter registered for account type` (`engine.go:612–615`). Форма аккаунта их не предлагает. Потребитель — администратор, который шлёт уведомления и отчёты правил автоматизации в рабочий чат.

Входящий webhook (`incoming_webhook`) — отдельный срез 041.

## Что входит
1. Адаптеры `SlackAdapter` и `RocketChatAdapter`: сообщение и файл отчёта.
2. Проверка настроек аккаунта и канала при сохранении для всех пяти типов.
3. Форма аккаунта: все пять типов и поля настроек. Без этого Rocket.Chat не настроить: ему нужны адрес сервера и ID пользователя.
4. Исправления, без которых новые каналы работают неверно:
   - секрет в тексте ошибки доставки;
   - HTML-письмо отчёта, которое уходит в чаты вместо текста;
   - неограниченное ожидание по `retry_after`;
   - отправка в отключённый канал или аккаунт.
5. Список внутренних хостов от оператора процесса: Rocket.Chat обычно стоит в корпоративной сети.
6. Удаление заглушки `POST /automation-accounts/:id/test`.

## Что не входит
- Входящий webhook — срез 041.
- Настоящая проверка соединения (`auth.test`, `/api/v1/me`, `getMe`). Заглушка, которая всегда отвечает «Connection successful (stub)», удаляется вместе с контрактом и функцией клиента: её никто не вызывает.
- Повтор отправки из журнала вместе с файлом отчёта: `DeliverReplay` посылает только текст (`engine.go:202–235`). Ограничение документируется.
- Запрет удалять аккаунт, у которого есть каналы: `Delete` — мягкая пометка, внешний ключ её не останавливает.
- Действие `generate_report` у правила `entity_event`: сейчас уходит текст без отчёта (`Engine.Evaluate` не различает действия).
- Slack incoming webhooks, Block Kit, треды, реакции, чтение сообщений.
- HTTP без TLS — ни для какого хоста. Свой корневой сертификат подключается средствами ОС или `SSL_CERT_FILE`.

## Решения

### Где живёт код
`internal/infrastructure/automation/delivery` — реализация порта `automation.Adapter` рядом с остальными адаптерами. Файлы `slack.go`, `rocketchat.go`, `http.go` (общие помощники). Регистрация — `buildAutomationEngine` (`internal/bootstrap/worker/worker.go:514`). Новых портов, таблиц и публичного API нет.

### Slack: бот-токен и Web API, а не incoming webhook
Модель «аккаунт → много каналов» совпадает с бот-токеном и ID канала. URL incoming webhook Slack привязан к одному каналу, сам является секретом (а `destination` видна в API и в таблице) и не принимает файлы.

- Секрет аккаунта — Bot User OAuth Token (`xoxb-…`), заголовок `Authorization: Bearer`. `config` пуст. `destination`: `channel_id`.
- Сообщение: `POST https://slack.com/api/chat.postMessage`, JSON `{"channel","text"}`.
- Файлы (`files.upload` отключён 12.11.2025, docs.slack.dev/reference/methods/files.upload):
  1. `POST files.getUploadURLExternal`, тело **`application/x-www-form-urlencoded`** (`filename`, `length`) — JSON этот метод не принимает;
  2. `POST` байтов на `upload_url`, успех — HTTP 200. Токен на этот адрес не посылается, перенаправления не выполняются. Адрес проверяется `urlsafe.ResolvePublicURLContext`, соединение закрепляется за проверенным IP;
  3. `POST files.completeUploadExternal`, JSON `{"files":[{"id","title"}],"channel_id","initial_comment"}` — один вызов на все файлы. Текст публикуется вместе с файлами, поэтому неудача на любом шаге не оставляет в канале половину сообщения.
- Ошибка Slack — `ok:false` и `error`, HTTP-статус при этом бывает 200. Адаптер проверяет и статус, и `ok`. Текст ошибки: метод и код, например `slack chat.postMessage: not_in_channel`.
- Управляющие символы `&`, `<`, `>` в `text` и в `initial_comment` заменяются на `&amp;`, `&lt;`, `&gt;` (docs.slack.dev/messaging/formatting-message-text). Иначе данные документа вроде `<!channel>` уведомят весь канал, а `ООО <Ромашка>` исчезнет. Цена: автор правила не может вставить `<url|текст>` или `<!here>`; голые адреса Slack превращает в ссылки сам, `*жирный*` и `_курсив_` работают.

### Rocket.Chat: REST API с Personal Access Token
- `config`: `base_url` (адрес сервера, допускается путь подкаталога), `user_id`. Секрет — Personal Access Token. Заголовки `X-Auth-Token` и `X-User-Id`. `destination`: `room_id` — ID комнаты: загрузка файла принимает только его.
- Сообщение: `POST {base_url}/api/v1/chat.postMessage`, JSON `{"roomId","text"}`. Лишние поля сервер отвергает.
- Файл: `POST /api/v1/rooms.media/{rid}` (multipart, поле `file`, тип части — `Attachment.MimeType`, а не `application/octet-stream`: серверы ограничивают типы файлов; ответ `file._id`), затем `POST /api/v1/rooms.mediaConfirm/{rid}/{fileId}`, JSON `{"msg"}`. Сначала загружаются все файлы, потом подтверждаются: сбой загрузки ничего не публикует. `msg` идёт с первым файлом, у остальных тело `{}`. `rooms.upload` удалён в 8.0. Поддерживаются серверы от 6.10.
- Адрес проверяется и закрепляется общим помощником с учётом списка внутренних хостов (ниже). Перенаправления не выполняются: Go пересылает `X-Auth-Token` на чужой хост. `room_id` и ID файла экранируются в пути; завершающий `/` в `base_url` допустим.
- Успех — HTTP 2xx и `success:true`. Текст ошибки: метод, статус, `errorType` или `error` (не больше 300 символов).
- `@all` и `@here` в тексте Rocket.Chat не экранирует; права `mention-all` и `mention-here` отбирают у роли бота. Это фиксируется в документации.

### Общие помощники HTTP (`http.go`)
- **Секрет не попадает в ошибку.** `http.Client` возвращает `*url.Error` с полным адресом. У Telegram токен стоит в адресе. Опыт Lead: `do request: Post "https://api.telegram.org/bot123456:SECRET-TOKEN/sendMessage": context deadline exceeded`. Этот текст пишется в `sys_automation_history.error_text`, `sys_automation_accounts.last_error`, `sys_outbox.last_error` и виден в интерфейсе. То же даёт `http.NewRequestWithContext`, если в токен попал перенос строки (опыт: `parse "https://api.telegram.org/bot123:SECRET\n/sendMessage"`). Помощник `transportError(err)` оставляет операцию и причину без адреса; `errors.Is` работает. Через него проходят ошибки создания запроса и отправки. Им пользуются Telegram (оба вызова), Webhook, Slack и Rocket.Chat.
- **Ожидание по лимиту.** Ответ 429: срок берётся из `Retry-After` (секунды или дата HTTP), у Rocket.Chat — из `X-RateLimit-Reset` (миллисекунды UTC), у Telegram — из `parameters.retry_after`. Ждём не дольше 10 секунд за раз и 20 секунд за весь `Deliver`, не больше 3 попыток, с уважением к `ctx`. Срок длиннее или неизвестен — ошибка: повтор сделает outbox или планировщик, у которого на запуск 2 минуты (`scheduler.go:226`). Тело каждой попытки создаётся заново. Правило действует и для `sendDocument` Telegram; нынешнее ожидание без предела (`delivery.go:237–256`) уходит.
- `newPinnedAutomationWebhookClient` получает таймаут параметром: 10 секунд для сообщений, 60 — для файлов.

### Внутренние хосты
`urlsafe` отвергает частные адреса, и это правильно по умолчанию. Но сервер чата на внедрениях стоит внутри сети, и публиковать его в интернет ради уведомлений нельзя.

- Переменная окружения воркера `AUTOMATION_INTERNAL_HOSTS`: имена через запятую, каждое — `host` или `host:port`. Задаёт её только оператор процесса; администратор тенанта её не видит и не меняет. По умолчанию пуста.
- Совпадение точное, без учёта регистра. Масок и диапазонов адресов нет: диапазон открыл бы тенанту всю сеть.
- Для хоста из списка разрешены частный адрес, суффикс `.internal` и указанный порт. Остаются HTTPS, проверка сертификата, закрепление IP, запрет перенаправлений. Loopback, link-local (в том числе `169.254.169.254`), неопределённые и групповые адреса запрещены всегда.
- Действует в адаптерах автоматизаций Rocket.Chat и Webhook (1С, WMS в той же сети). `upload_url` Slack и вебхуки мерчантов крипто идут через прежние функции `urlsafe`, список на них не влияет.
- Реализация — новая функция в `urlsafe` с тем же разбором адреса; ошибочная запись в переменной останавливает запуск воркера с понятным сообщением.

### Содержимое сообщения
Порт доставки принимает одну строку `payload`. `HandleScheduledReportRule` кладёт в неё HTML-письмо (`engine.go:313–345`), поэтому Telegram уже сейчас получает подписью к файлу начало HTML-документа, подписчики «пользователь» и «роль» — HTML в уведомлении, а `EmailAdapter` без `content_type` в настройках шлёт HTML как `text/plain`.

Вместо строки — `automation.Message{Subject, Text, HTML}` в `DeliveryTask` и `Adapter.Deliver`. Порт внутренний, в SDK не публикуется.
- `Text` есть всегда: у отчёта — название, период, число строк и текст шаблона правила, если он задан. Чаты, webhook и внутренние уведомления читают только его.
- `HTML` и `Subject` заполняет отчёт. `EmailAdapter` при непустом `HTML` посылает его как `text/html` независимо от `content_type` аккаунта; при непустом `Subject` берёт тему из него, иначе — прежнее правило первой строки.
- Журнал хранит `Text`.

### Отключённые канал и аккаунт
Форма канала показывает «Активен» и «Откл.», а движок шлёт в любом случае. Если выключен канал или его аккаунт, движок не вызывает адаптер, пишет в журнал `skipped` с причиной, не возвращает ошибку (повтора нет) и не трогает статус аккаунта и счётчики правила. Это относится и к повтору из журнала.

### Проверка настроек
В домене: `AccountType.ValidateConfig(config)` и `AccountType.ValidateDestination(destination)`. Без сети и БД.

| Тип | `config` | `destination` |
|---|---|---|
| `telegram` | — | `chat_id`: непустая строка или целое, не ноль |
| `email` | `smtp_host`; `from` — адрес; `smtp_port`, если задан, — 1–65535 строкой или целым | `to` — строка (в том числе через запятую) или массив; каждый адрес верен, пустых нет |
| `webhook` | — | `url` — абсолютный `https://` |
| `slack` | — | `channel_id` вида `^[CGD][A-Z0-9]{2,}$` |
| `rocketchat` | `base_url` — абсолютный `https://` без запроса и фрагмента; `user_id` | `room_id` |

Ошибка — 400 с `field` вида `config.base_url`. Правило применяет доменный сервис `automations.SettingsService` (аккаунты и каналы), обработчики вызывают его вместо репозиториев. Изменение аккаунта: сервис читает тип и проверяет `config`; тип после создания не меняется. Запись канала идёт в одной транзакции: чтение аккаунта с `FOR SHARE` (`deletion_mark = FALSE`), проверка `destination`, запись. Блокировка нужна потому, что удаление аккаунта — `UPDATE`, и внешний ключ его не видит. Нет аккаунта — 400 по полю `accountId`.

`EmailAdapter` разбирает строку `to` по запятым: форма канала обещает «user@example.com, user2@example.com», а адаптер отдаёт всю строку одним получателем. `smtp_port` он принимает строкой и числом: сейчас число молча превращается в 587.

### Фронтенд
- `accounts-tab.tsx`: список типов строится из `ACCOUNT_TYPE_META`; поля настроек — из `getAccountConfigFields` (сейчас её никто не вызывает, и `config` всегда `{}`: SMTP через интерфейс не настроить). При изменении незнакомые ключи `config` сохраняются, `isActive` берётся из аккаунта, а не всегда `true`.
- Динамические поля аккаунта и канала рисует один компонент `components/settings/integrations/config-fields.tsx`; разметка из `channels-tab.tsx` переезжает в него.
- У `parse_mode` Telegram есть пункт с `value: ""`. Radix `SelectItem` на пустом значении бросает исключение (`@radix-ui/react-select/dist/index.mjs:825`). `ConfigFields` показывает такой пункт через внутреннее значение-заместитель и пишет в состояние пустую строку; пустые значения в `config` не отправляются.
- Обязательные поля проверяются до отправки; ошибка поля связана с ним через `aria-describedby`. Секрет обязателен при создании `telegram`, `slack`, `rocketchat`.
- Обе формы правят исходный объект: меняются и удаляются только поля из описания, незнакомые ключи сохраняют значение и тип (сейчас `channels-tab.tsx:74–78` превращает их в строки). Обязательные поля канала проверяются так же, как у аккаунта; узкое приведение типа в `channels-tab.tsx:51` убирается.
- Подписи: Slack — «Bot User OAuth Token», `channel_id` — «ID канала»; Rocket.Chat — «Адрес сервера», «ID пользователя», «Personal Access Token», «ID комнаты».

### Отвергнуто
- Отправлять в Slack через существующий `webhook`-адаптер с готовым JSON: нет файлов, секрет в открытом `destination`, ошибки `ok:false` считаются успехом.
- Общий интерфейс «чат-провайдер» над двумя адаптерами: потоки разные, общее — только HTTP-помощники.
- Частичная отправка с запоминанием подписчиков: повтор рассылки остаётся общим правилом движка (`worker-reliability.md`).

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции трёх историй, существующие данные | Таблицы те же; в `db/migrations/00004_platform.sql` комментарии о форме `config` и `destination` дополняются двумя типами и приводятся к именам, которые читает код. Существующий аккаунт с неполным `config` продолжает отправку как раньше; при следующей записи потребуются обязательные поля |
| HTTP API, `null`/пропуск поля, сгенерированные контракты | Формы тел не меняются. Пропущенный `config`/`destination` — пустой объект, теперь он отвергается для типов с обязательными полями. `automation-meta` отдаёт ровно пять типов аккаунта: добавлены `slack` и `rocketchat`, убран `internal_notification`, который домен отвергает. Маршрут `automation-accounts/:id/test` удалён, контракты перегенерированы |
| Формы и списки фронта: отображение, очистка значения, черновики форм | Диалог аккаунта получает поля настроек; очищенное поле удаляется из `config`. Черновиков у диалогов нет |
| Права: роли, FLS, RLS | Не затрагивает: маршруты остаются под `system:admin` и step-up |
| Фильтры, поиск в списке, `isNull`/`isNotNull` | Не затрагивает: у списков аккаунтов и каналов фильтров нет |
| Поиск ссылок и связанные документы | Не затрагивает: настройки автоматизаций — не объекты метаданных |
| Удаление помеченных | Не затрагивает: таблицы `sys_*` в план удаления не входят |
| Загрузка и выгрузка XLSX | Не затрагивает; файл отчёта по расписанию теперь доставляется и в два чата |
| Проведение, перепроведение, регистры | Не затрагивает |
| Хуки, outbox, автоматизации, уведомления | Два адаптера; `Message` вместо строки; отключённые каналы пропускаются. Семантика at least once сохраняется: повтор шлёт всем подписчикам заново и заново строит отчёт |
| Отчёты и дерево полей | Построение отчёта не меняется, меняется только сопроводительный текст |
| Печатные формы | Не затрагивает |
| Транзакции и конкурентная запись | HTTP — вне транзакций, как у остальных адаптеров. Запись канала — одна короткая транзакция с `FOR SHARE` на аккаунте; версии объектов проверяются как раньше |
| Многоарендность | Адаптеры без состояния тенанта: адрес, секрет и канал приходят аргументами. Список внутренних хостов — общий для процесса |
| `pkg/sdk` и его версия | Не затрагивает: адаптеры не публикуются |

## Файлы
| Файл | Что |
|---|---|
| `internal/infrastructure/automation/delivery/http.go` | новый: `transportError`, отправка с ожиданием 429, закреплённый клиент (переезжает из `delivery.go`) |
| `internal/infrastructure/automation/delivery/slack.go`, `slack_test.go` | новые |
| `internal/infrastructure/automation/delivery/rocketchat.go`, `rocketchat_test.go` | новые |
| `internal/infrastructure/automation/delivery/delivery.go`, `delivery_test.go` | Telegram и Webhook — через помощники; `to` по запятым |
| `internal/bootstrap/worker/worker.go` | регистрация адаптеров, `AUTOMATION_INTERNAL_HOSTS` |
| `configs/.env.example`, `single-tenant-deployment/.env.example`, `docker-compose.yml` | переменная воркера |
| `internal/infrastructure/urlsafe/validate.go` и тест | разрешение адреса со списком внутренних хостов |
| `internal/application/automation/engine.go` и тесты, `internal/infrastructure/automation/adapters/notification.go`, `worker_reliability_integration_test.go` | `Message`, пропуск отключённых |
| `internal/domain/automations/account.go`, `channel.go`, `settings_service.go`, `repository.go`, `validation_test.go` | проверки и сервис; чтение аккаунта `FOR SHARE` в порту и `automation_account_repo.go` |
| `internal/infrastructure/http/v1/handlers/service_account.go`, `automation_channels.go`, `automation_meta.go`, `routes_system.go` | проверка при записи, типы в метаданных |
| `internal/infrastructure/http/v1/automation_settings_integration_test.go` | новый |
| `db/migrations/00004_platform.sql` | комментарии |
| `frontend/components/settings/integrations/accounts-tab.tsx`, `channels-tab.tsx`, `config-fields.tsx` | поля настроек |
| `internal/infrastructure/http/contracts/automation.go`, `frontend/lib/generated/*`, `frontend/lib/api/automation.ts` | удаление `/test` |
| `frontend/lib/automation-helpers.ts` | поля и подписи двух типов |
| `frontend/tests/automation-accounts.spec.ts`, `frontend/tests/unit/automation-helpers.spec.ts` | новые |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| S1 | Slack: сообщение уходит в канал | `delivery` · `TestSlackPostsMessage` | `httptest`: путь `/chat.postMessage`, `Authorization: Bearer xoxb-…`, тело равно `{"channel":"C0123","text":"…"}`; текст `A & B <!channel>` уходит как `A &amp; B &lt;!channel&gt;` |
| S2 | Slack: отказ при HTTP 200 — ошибка | `delivery` · `TestSlackReportsAPIErrors` | `{"ok":false,"error":"not_in_channel"}` → ошибка с методом и кодом; не-JSON и статус 500 → ошибка; токена в тексте нет |
| S3 | Slack: файлы и текст публикуются одним последним вызовом | `delivery` · `TestSlackUploadsFiles` | порядок трёх вызовов; первый — form-urlencoded с верным `length`; `initial_comment` экранирован; `ok:false` на шагах 1 и 3 и перенаправление на шаге 2 — ошибка; на `upload_url` нет `Authorization` и байты совпадают; один `completeUploadExternal` на два файла с `initial_comment`; при ошибке загрузки он не вызывается; `upload_url` на `http://` или частный адрес отвергается |
| R1 | Rocket.Chat: сообщение уходит в комнату | `delivery` · `TestRocketChatPostsMessage` | путь с подкаталогом `base_url`, оба заголовка, тело ровно `{"roomId","text"}`; `base_url` с `/` на конце даёт тот же путь; `success:false` при 200 и 400, статус 500 и не-JSON → ошибка без токена не длиннее 300 символов ответа |
| R2 | Rocket.Chat: файл | `delivery` · `TestRocketChatUploadsFile` | multipart-поле `file` с именем, байтами и типом из `MimeType`; оба файла загружены до первого `mediaConfirm`; сбой второй загрузки — ни одного подтверждения; `msg` только у первого, у второго тело `{}`; `room_id` и ID файла со `/` экранированы |
| R3 | Rocket.Chat: токен не уходит на чужой хост | `delivery` · `TestRocketChatDoesNotFollowRedirects` | ответ 307 → ошибка, второго запроса нет; `http://`, `localhost` и частный IP отвергаются до запроса |
| H1 | Секрет не попадает в ошибку | `delivery` · `TestTransportErrorsHideSecrets` | для Telegram (сообщение и файл), Webhook, Slack, Rocket.Chat: сбой соединения и перенос строки в токене → в тексте нет токена и адреса, причина есть; `errors.Is(err, context.DeadlineExceeded)` сохраняется |
| H2 | Ожидание по 429 ограничено | `delivery` · `TestRateLimitWaitIsBounded` | короткий срок (`Retry-After` секундами и датой, `X-RateLimit-Reset`, `retry_after` Telegram для сообщения и файла) → повтор с тем же непустым телом и успех; срок больше 10 секунд, сумма больше 20 или срок неизвестен → ошибка без ожидания; отмена `ctx` прерывает ожидание. Часы и ожидание подменяются, тест не спит |
| E1 | HTML-письмо отчёта получает только email | `application/automation` · `TestReportMessage`; `delivery` · `TestEmailSendsHTMLReport` | `Text` содержит название, период, число строк и текст шаблона, без `<html`; `HTML` и `Subject` заполнены; email с пустым `content_type` посылает `text/html` и тему из `Subject`; обычное правило — прежние тип и тема; внутреннее уведомление и журнал получают `Text` |
| E2 | Отключённые канал и аккаунт не получают сообщений | `application/automation` · `TestInactiveChannelsAreSkipped` | для выключенного канала и выключенного аккаунта: адаптер не вызван, ошибки нет, журнал `skipped` с причиной, статус аккаунта и счётчики не тронуты, второй подписчик доставлен; то же при повторе из журнала |
| N1 | Внутренний хост доступен только из списка оператора | `urlsafe` · `TestInternalHosts`; `bootstrap/worker` · `TestInternalHostsConfiguration` | без списка частный адрес отвергнут; точное имя и порт из списка разрешены; другой порт, поддомен, `http://` отвергнуты; loopback и `169.254.169.254` отвергнуты и для хоста из списка; неверная запись — ошибка запуска; `ResolvePublicURL` не изменился |
| V1 | Настройки проверяются при записи | `domain/automations` · `TestAccountSettingsValidation`; интеграционный `http/v1` · `TestAutomationSettings` | таблица по пяти типам; HTTP: создание и изменение аккаунта `rocketchat` без `base_url` → 400 и `field=config.base_url`, в БД изменений нет; канал Slack с `#general` → 400; канал с несуществующим или помеченным на удаление аккаунтом → 400 по `accountId`; перенос канала на аккаунт другого типа со старым `destination` → 400; числовой `chat_id` принят; `GET /automation-meta` отдаёт ровно пять типов; `POST …/test` → 404; верные записи проходят |
| M1 | Несколько получателей в `to` | `delivery` · `TestEmailRecipients` | `"a@x.com, b@x.com"` → два получателя; массив — как раньше; `smtp_port` числом 465 и строкой `"465"` дают один порт |
| F1 | Аккаунты настраиваются в интерфейсе | `frontend/tests/automation-accounts.spec.ts` | создание Slack, Rocket.Chat, SMTP: тело запроса с `config`; без обязательного поля запроса нет, фокус на поле; выбор «Не задан» в Parse Mode не роняет форму; изменение отключённого аккаунта с незнакомым ключом `config` сохраняет и ключ, и `isActive:false`; очищенное необязательное поле уходит из `config`, незнакомый объект `headers` сохраняет тип; каналы Slack и Rocket.Chat отправляют `channel_id` и `room_id`; пустое обязательное поле канала блокирует отправку |
| F2 | Метаданные форм полны | `frontend/tests/unit/automation-helpers.spec.ts` | у каждого типа из `ACCOUNT_TYPE_META` есть подпись секрета и обязательное поле `destination` |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./internal/architecture/...
go test -short ./internal/infrastructure/automation/... ./internal/application/automation/... ./internal/domain/automations/... ./internal/infrastructure/urlsafe/... ./internal/bootstrap/worker/...
golangci-lint run ./internal/infrastructure/automation/... ./internal/application/automation/... ./internal/domain/automations/...
go run ./cmd/http-contracts -check
(cd frontend && npx tsc --noEmit && npm run lint)
```
Тесты не обращаются к настоящим Slack, Rocket.Chat и Telegram: базовый адрес, разрешение имён и фабрика клиента подменяются полями адаптера, как у `WebhookAdapter`.

```bash
METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable \
  go test -tags integration -p=1 -count=1 -v -run TestAutomationSettings ./internal/infrastructure/http/v1/
```

## Документация
- `docs/systems/automation-engine.md`: таблица каналов (секрет, `config`, `destination`, файлы); как получить токен и права Slack (`chat:write`, `files:write`, бот добавлен в канал) и Rocket.Chat (Personal Access Token с «Ignore Two Factor Authentication», версия от 6.10, HTTPS); `AUTOMATION_INTERNAL_HOSTS`; экранирование Slack, права `mention-all` и `mention-here`; текст отчёта для чатов; секреты в ошибках; отключённые каналы; повтор из журнала не прикладывает файл.
- `docs/operations/worker-reliability.md`: правило ожидания 429.
- `docs/operations/production-deployment.md`: `AUTOMATION_INTERNAL_HOSTS` и её риск.
