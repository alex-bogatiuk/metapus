Ты — архитектор ERP в регламенте «Консенсус двух архитекторов». Оцени черновик спецификации `.agents/consensus/tasks/040-chat-channels/spec.md`: доставка автоматизаций в Slack и Rocket.Chat. Решение реализовать оба канала принял пользователь, его не пересматриваем. Входящий webhook — отдельный срез 041, его здесь не оценивай.

Прочитай код:
- `internal/application/automation/engine.go` (типы 25–90, `HandleScheduledReportRule`, `Deliver`, `deliverToChannelCached`, `deliverInternal`, `DeliverReplay`);
- `internal/infrastructure/automation/delivery/delivery.go`, `internal/infrastructure/urlsafe/validate.go`, `internal/infrastructure/automation/reporting/email_renderer.go`;
- `internal/bootstrap/worker/worker.go:505–550`;
- `internal/domain/automations/account.go`, `channel.go`; `internal/infrastructure/http/v1/handlers/service_account.go`, `automation_channels.go`, `automation_meta.go`;
- `internal/infrastructure/storage/postgres/automation_account_repo.go`, `automation_channel_repo.go`; `internal/infrastructure/demoseed/demoseed.go`;
- `frontend/components/settings/integrations/accounts-tab.tsx`, `channels-tab.tsx`, `frontend/lib/automation-helpers.ts`.

Документы: `docs/systems/automation-engine.md`, `docs/operations/worker-reliability.md`, `.claude/skills/metapus-architecture/SKILL.md`.

Можешь сверяться с веб-документацией: docs.slack.dev (chat.postMessage, files.getUploadURLExternal, files.completeUploadExternal, formatting), docs.rocket.chat (chat.postMessage, rooms.media, rooms.mediaConfirm, personal access tokens).

Оцени по схеме design-verdict:
- верен ли выбор бот-токена Slack и Personal Access Token Rocket.Chat; нет ли ошибок в протоколе обмена и обработке ответов;
- запрет частной сети и HTTP для Rocket.Chat: его часто ставят внутри корпоративной сети. Приемлемо ли это ограничение в первом срезе, или нужен явный список разрешённых адресов от оператора процесса (не от администратора тенанта)?
- полное экранирование `& < >` в Slack против возможности автора правила вставлять ссылки и упоминания;
- поведение при повторах: что задвоится, что потеряется;
- `EmailPayload` в `DeliveryTask` и выбор по типу аккаунта — правильное ли это место;
- проверка настроек при записи: не сломает ли существующие аккаунты, демо-данные и рабочие сценарии;
- верно ли вынесены из среза флаг «Активен», `generate_report` для `entity_event` и заглушка проверки соединения, или что-то из этого делает срез некорректным;
- полнота раздела сквозных механизмов и доказательность критериев.

Каждое возражение — с файлом и строкой. Факты, которые не можешь проверить запуском, помечай как гипотезу: Lead проверит их опытом.
