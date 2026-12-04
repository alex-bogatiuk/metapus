# Задача 005, ревью, цикл 1

Проведи ревью реализации среза по спецификации `.agents/consensus/tasks/005-remove-legacy-settlement/spec.md` (статус agreed; решения раунда проектирования — `design-discussion.md`).

Материал:
- полный diff от `HEAD`, включая удалённые и новые файлы: `.agents/consensus/tasks/005-remove-legacy-settlement/diff-r1.patch`. Код рабочего дерева можно читать напрямую;
- отчёт исполнителя с матрицей «критерий → тест»: `sol-r1.md`. Это материал для проверки, а не истина: открой каждый тест и убедись, что он доказывает критерий целиком;
- `gates-r1.log` (всё зелёное), `integration-r1.log` (две строки файла `integration`), `coverage-r1.txt`;
- файлы скилла `.agents/skills/metapus-architecture/SKILL.md` и `references/boundaries.md` правил Lead (песочница Sol не дала их записать) — они тоже часть среза.

Начни с матрицы критериев, затем изменённые функции целиком. Особое внимание:
- не осталось ли в коде, тестах, документах и комментариях ссылок на удалённое (`reg_settlement`, `SettlementMovement`, `LineCounter`, `GetLineCount`, `DefaultRecorders`, `DeleteMovementsByRecorder`, `00004_settlement`);
- согласованность версий: `sdk.APIVersion`, `APIVersion()` всех конфигураций, `trade` 2.0.0 и `automotive.BaseVersion`, CHANGELOG;
- правило «до первого production-релиза» и порядок перехода — одинаково ли сформулированы во всех документах и в скилле, не осталось ли противоречащих фраз.

Замечания нумеруй N1, N2, …. Поле `cause` выбирай по определениям схемы: `tooling_gap` — если проблему должны были поймать gates или шаблон спецификации. Отвечай по схеме `review-verdict.json`.
