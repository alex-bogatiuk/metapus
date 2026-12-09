Gates цикла 1 красные: `.agents/consensus/tasks/022-register-import/gates-r1.log`, шаг `tests`.

```
--- FAIL: TestCompatible (0.00s)
    sdk_test.go:8: APIVersion = "5.7.0", want 5.6.0
FAIL	github.com/alex-bogatiuk/metapus/pkg/sdk
```

Обнови `pkg/sdk/sdk_test.go` под версию 5.7.0 (таблица совместимости тоже), прогони `go test -short ./pkg/sdk/...` и допиши в отчёт короткий раздел «Исправление gates».
