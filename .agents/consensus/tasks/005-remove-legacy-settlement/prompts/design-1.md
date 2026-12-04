# Задача 005, проектирование, раунд 1

Оцени черновик спецификации среза: `.agents/consensus/tasks/005-remove-legacy-settlement/spec.md` — удаление из платформы старого регистра взаиморасчётов (`reg_settlement_*`), написанного вручную, после того как срез 004 ввёл декларативные регистры расчётов в базе `trade`.

Решения владельца, которые не обсуждаются:
- старый регистр удаляется, а не переводится или сохраняется;
- рабочих клиентов и развёрнутого стенда нет, старый функционал поддерживать не нужно. Поэтому файл `db/migrations/00004_settlement.sql` удаляется (без новой миграции `00011`), а удаление из `pkg/sdk` идёт сразу мажорной версией 4.0.0 без периода `Deprecated`. Это правило «до первого production-релиза» записывается в документацию.

Обсуждать можно, как это сделать правильно и что черновик упустил.

Прочитай перед ответом:
- регламент: `.agents/consensus/protocol.md` (этап 1), шаблон `.agents/consensus/templates/spec.md`;
- срез 004 и его обсуждение — откуда взялся этот срез: `.agents/consensus/tasks/004-trade-settlements/spec.md` (раздел «Что не входит»), `design-discussion.md`, твои возражения N2, N3, N8 в `neon-design-1.json` (часть их снята решением владельца);
- старый регистр и его потребители: `internal/domain/registers/settlement/`, `internal/infrastructure/storage/postgres/register_repo/settlement.go`, `internal/core/entity/register.go`, `internal/domain/posting/{engine,visitor,recorder}.go`, `internal/infrastructure/http/v1/routes_documents.go`, `db/migrations/00004_settlement.sql`;
- миграции и их проверки: `db/migrations/README.md`, `docs/reference/development-rules.md` §6, `internal/core/version/`, `internal/infrastructure/storage/postgres/migration/` (особенно `crypto_contract_test.go`, `runner_integration_test.go`, `history_integration_test.go`), `db/` (`dbassets`), goose v3.27.0 (`Provider`: как он ведёт себя с применённой версией, файла которой нет);
- `pkg/sdk/posting/posting.go`, `pkg/sdk/sdk.go`, `docs/sdk/README.md` (версионирование), `docs/sdk/CHANGELOG.md`, `internal/configuration/stack.go` и проверка версий API;
- консенсус-gates: `.agents/consensus/bin/gates` (функция `integration` — Lead изменил её под тесты миграций в этом срезе) и файл `integration` задачи.

Что проверить в первую очередь:
1. Верны ли утверждения черновика о коде: что регистр никто не пишет; полон ли список удаляемого (код, тесты, документы, комментарии); что сломается при удалении файла `00004` (тесты, `dbassets`, goose на свежей и на существующей базе, проверка схемы тенанта). Неверное утверждение — `blocker` или `major` с `file:line`.
2. `pkg/sdk` 4.0.0: всё ли нужно для мажорной версии (все конфигурации, `none`, стек базы и надстройки, `CheckStack`, документация, `sdktest`); нет ли символов, которые стоит удалить вместе с этими или оставить.
3. Раздел «Сквозные механизмы платформы»: нет ли механизма, который срез задевает, а черновик пропустил.
4. Формулировка правила «до первого production-релиза» для платформенных миграций и `pkg/sdk`: не противоречит ли она другим документам и тестам репозитория и что будет при первом релизе.
5. Критерии приёмки: каждый ли проверяем и доказывает ли названный тест критерий целиком; полезен ли критерий 6.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, … — номера сохраняются в следующих раундах.
