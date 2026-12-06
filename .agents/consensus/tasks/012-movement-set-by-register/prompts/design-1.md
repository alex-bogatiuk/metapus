# Задача 012, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/012-movement-set-by-register/spec.md`. Задача — переименовать API набора движений проведения (`posting.MovementSet`: `Extensions`/`SetExtension`/`GetExtension` → закрытая карта, `SetMovements`/`Movements`), убрать из набора служебный маркер `accumulation.collected` и выпустить это как SDK 5.0.0.

Контекст. Стадия MVP: клиентов нет, слоёв совместимости не делаем (`.agents/rules/GLOBAL.md` §0). Дорелизное правило SDK — `docs/sdk/README.md`, «Версионирование»; прецедент — раздел 4.0.0 в `docs/sdk/CHANGELOG.md`.

Прочитай:
- `docs/systems/posting-engine.md` (§1, «Декларативные регистры», контроль остатков), `docs/sdk/README.md` («Версионирование»), `docs/sdk/CHANGELOG.md` (4.0.0–4.2.0);
- `internal/domain/posting/engine.go` (`MovementSet`, `Post`: планирующий visitor, `collectMovements`, `IsEmpty`), `recorder.go`, `visitor.go`, `engine_test.go`;
- `internal/domain/registers/accumulation/movements.go` (`Visitor`, `_collected`, `Install`), `register.go`, `control.go`; `internal/domain/registers/information/register.go`;
- `internal/infrastructure/http/v1/auto_movements.go` (`InstallRegisters`);
- `internal/configuration/crypto/domain/registers/cryptoposting/`, `internal/configuration/crypto/infrastructure/crypto/cryptoregisters/module.go`;
- `pkg/sdk/posting/posting.go`, `pkg/sdk/sdk.go`, `pkg/sdk/sdk_test.go`, `internal/configuration/stack_test.go`, `APIVersion` в `configurations/*/content/configuration.go` и `internal/configuration/crypto/content/configuration.go`.

Оцени:
1. Удаление маркера `_collected`: есть ли путь проведения, где `accumulation.Visitor` вызывается на одном наборе дважды или где маркер что-то защищал (планирующий visitor, `e.visitors`, контроль остатков `BeginControl`, перепроведение, пакетное проведение, воркер, тесты конфигураций). Безопасна ли повторная запись по ключу.
2. Изменение поведения `IsEmpty()` и предупреждения «document generated no movements»: не опирается ли на непустой набор кто-то ещё (recorder, контролёр, crypto).
3. Имена `SetMovements` / `Movements` и закрытая карта: удобны ли они recorder-ам и тестам конфигураций; не нужен ли перебор ключей (кому и зачем).
4. Мажорная версия SDK 5.0.0 и переход всех конфигураций: верно ли применено правило, все ли места версий перечислены.
5. Критерии приёмки: докажут ли тесты утверждения, не пропущены ли состояния (пустой сбор, повторный сбор, документ с надстроечным источником без записей).

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, ….
