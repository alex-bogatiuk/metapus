# 012 — ревью, цикл 1

Gates зелёные (`gates-r1.log`, `integration-r1.log`: 7 строк, все с PASS). Без покрытия 3 изменённые строки — закрыты тестами Lead (R3).

| # | Важность | Кто нашёл | Решение |
|---|---|---|---|
| R1 / L3 | major (Neon) / minor (Lead) | neon, lead | принято, правит Lead: `.agents/skills/metapus-architecture/references/patterns.md:137-138` → `set.SetMovements` / `set.Movements`, «под ключом регистра», пустые движения ключа не создают. Песочница Sol не пишет в `.agents/skills` — `tooling_gap`; нового цикла Sol не нужно |
| R2 | minor | neon | принято: три теста, затронутых правками линтера, прогнаны отдельно через `cmd/integration-test` — `TestExtensionReferences`, `TestPlatformFundingTakesTheRemainderOnlyAfterAnotherOperatorApproves`, `TestWorkerDatabaseRoleDeniesWhatTheWorkerMustNotTouch` — PASS. Правки линтера оставлены (утверждения не менялись). Причина — спецификация требовала полный `golangci-lint --build-tags integration`, а gates гоняют `--new-from-rev=HEAD` без тега: в следующих спецификациях Lead пишет lint с `--new-from-rev=HEAD` |
| R3 / L1 / L2 | minor | neon, lead | принято, правит Lead: в `TestMovementSetKeepsMovementsByRegister` — `byRegister == nil` после опустошения, пустой срез на пустом наборе не создаёт карту, не-коллекция хранится как есть; новый `TestDefaultPlanningVisitorIgnoresNil`. `go test ./internal/domain/posting/` — ok |
| R4 / L4 | nit | neon, lead | принято: шаблон `\bCryptoBalanceMovements\(`; финальный `git grep` пуст (код выхода 1). Ошибка шаблона — Lead |
| R5 | nit | neon | принято, правит Lead: `posting-engine.md` — «ставить его через `AddVisitor` нельзя»; CHANGELOG 5.0.0 называет публичные установщики (`v1.InstallRegisters`, `accumulation.Install`, `information.Install`) |

## Решение
Принятых `blocker` нет. Единственный `major` (R1) — документ вне песочницы Sol, исправлен Lead. Задача одобрена без второго цикла.
