# Задача 008, ревью, цикл 1

Проверь реализацию `.agents/consensus/tasks/008-dead-code/spec.md` (agreed; обсуждение — `design-discussion.md`).

Материал:
- полный diff от `HEAD`: `.agents/consensus/tasks/008-dead-code/diff-r1.patch`; рабочее дерево содержит те же изменения;
- отчёт исполнителя `sol-r1.md` — материал для проверки, не истина;
- `gates-r1.log`, `integration-r1.log`, `coverage-r1.txt`.

`cmd/integration-test` (приём аргументов `go test`) изменил Lead: без этого gates не могли запустить тесты, которым нужна база с миграциями. Проверь и это изменение.

Что проверить:
1. Каждый критерий: доказывает ли названный тест своё утверждение. Открой тесты, а не матрицу.
2. Полноту удаления: не осталось ли `scale` у элемента фильтра, `logIndex`, `DefaultStuckTimeout`, `CryptoNetworkOperationCoordinator`, `ListContent.loading`, реэкспортов `internal/platform` в коде, тестах, документации, сгенерированных файлах и SDK.
3. Строгий разбор вложенного `filter` в выгрузке и массовом действии: нет ли третьего POST-входа с `[]filter.Item`, который остался нестрогим.
4. Согласованность Merchant API: DTO, маппер, OpenAPI, Go и TS SDK, фронтенд-типы крипто, документация.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, …
