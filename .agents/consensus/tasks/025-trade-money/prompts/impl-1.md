Реализуй `.agents/consensus/tasks/025-trade-money/spec.md`.

- Делай ровно то, что в спецификации, — ничего лишнего. Решения в разделе «Решения» уже согласованы, не пересматривай их.
- Не трогай файл `cmd/scaffold/register_import_measure_integration_test.go`: в нём чужая незакоммиченная правка, к срезу она не относится. Не трогай `.agents/`, кроме своего отчёта, и ничего не коммить.
- Прогони проверки из раздела «Проверки» и интеграционные тесты (`go run ./cmd/integration-test -v ./configurations/trade/... ./configurations/automotive/...` с `METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable`), а также браузерный тест критерия 16 на сборке trade (`E2E_CONFIGURATION=trade npx playwright test tests/money-currency-scale.spec.ts` из `frontend/`).
- В отчёте: что сделано по пунктам спецификации, матрица «критерий приёмки → тест (пакет · имя) → ключевая проверка» по всем 16 критериям, результаты проверок с последними строками вывода, и всё, что не удалось или сделано иначе, с причиной.
