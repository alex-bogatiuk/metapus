Gates цикла 2 красные по `lint` (`golangci-lint run --new-from-rev=HEAD ./...`):

```
internal/architecture/addon_registers_test.go:135:34: SA1019: go/ast.Object has been deprecated since Go 1.22 ... (staticcheck)
internal/architecture/addon_registers_test.go:143:38: SA1019: go/ast.Object has been deprecated ...
internal/architecture/addon_registers_test.go:149:27: SA1019: go/ast.Object has been deprecated ...
```

Перепиши трассировку в `TestAddOnsDoNotWriteBaseRegisters` без `go/ast.Object` (и без `ident.Obj`): например, через `go/types` (`types.Config{Importer: …, Error: func(error){}}` с `Info.Defs/Uses`, где `types.Object` даёт идентичность переменной), либо собственным разрешением областей видимости. Без `//nolint`. Все случаи синтетического примера (позднее объявление, соседний файл, локальное и пакетное переприсваивание, затенение) и проверка рабочего кода должны остаться.

Остальные изменения рабочего дерева в `frontend/*`, `internal/bootstrap/worker/worker.go`, `internal/domain/viewpolicy/*`, `internal/infrastructure/automation/*`, `docs/systems/automation-engine.md` — чужая работа, не трогай их; падение `unit-fe` к тебе не относится.

Проверь `golangci-lint run --new-from-rev=HEAD ./internal/architecture/...` и `go test -short ./internal/architecture/...`, допиши в отчёт `sol-r2.md` раздел о правке.
