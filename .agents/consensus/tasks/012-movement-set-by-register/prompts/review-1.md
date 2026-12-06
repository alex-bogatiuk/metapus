# Задача 012, ревью, цикл 1

Проверь реализацию задачи по спецификации `.agents/consensus/tasks/012-movement-set-by-register/spec.md` (согласованная версия; обсуждение — `design-discussion.md`).

Материал:
- diff цикла: `.agents/consensus/tasks/012-movement-set-by-register/diff-r1.patch` (всё от `HEAD`);
- отчёт исполнителя с матрицей критериев: `.agents/consensus/tasks/012-movement-set-by-register/sol-r1.md`;
- непокрытые изменённые строки: `.agents/consensus/tasks/012-movement-set-by-register/coverage-r1.txt`;
- gates зелёные: `gates-r1.log`, интеграционные — `integration-r1.log`.

Что проверить:
1. Каждый критерий приёмки: открой тест и убедись, что он доказывает утверждение целиком, во всех названных состояниях.
2. `internal/domain/posting/engine.go` целиком: `MovementSet`, проверка дубликата visitor во всех путях установки, нет ли способа поставить общий visitor дважды в обход проверки.
3. Все потребители набора (`cryptoposting`, `accumulation`, `information`, `control.go`): не изменилось ли поведение при отсутствии ключа (раньше пустой срез мог лежать в наборе, теперь ключа нет).
4. Отступления Sol: правки в интеграционных тестах `cmd/scaffold` и `crypto_repo` ради линтера, удалённый `native_funding_history_integration_test.go`; не изменены ли утверждения тестов.
5. Документация и CHANGELOG 5.0.0.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй R1, R2, ….
