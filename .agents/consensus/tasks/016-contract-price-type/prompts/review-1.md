# Задача 016, ревью, цикл 1

Проверь реализацию среза 016 «Вид цен по договору» по согласованной спецификации.

Материалы:
- спецификация: `.agents/consensus/tasks/016-contract-price-type/spec.md` (решения раунда 1 — `design-discussion.md`);
- полный diff от HEAD, включая новые файлы: `.agents/consensus/tasks/016-contract-price-type/diff-r1.patch`;
- отчёт исполнителя с матрицей «критерий → тест»: `.agents/consensus/tasks/016-contract-price-type/sol-r1.md`;
- изменённые строки без покрытия: `.agents/consensus/tasks/016-contract-price-type/coverage-r1.txt`;
- gates зелёные: `.agents/consensus/tasks/016-contract-price-type/gates-r1.log`.

Читай изменённые функции целиком в рабочем дереве, а не только куски diff. Проверь:
1. Каждый критерий приёмки: тест действительно доказывает утверждение во всех названных состояниях (открой каждый тест).

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, …; у каждого — файл, строка, тяжесть и причина (`spec_gap`, `executor_error`, `design_change`, `pre_existing`, `tooling_gap`).

Особое внимание:
2. Платформа: `RegisterExtensionTable` у обоих `ExtendedRepository` — работают ли фильтры и поиск всех расширений, нет ли двойной регистрации таблицы, покрыт ли путь документа (`coverage-r1.txt`).
3. Новый файл `pkg/sdk/sdktest/router.go` — его нет в спецификации (отступление Sol). Допустим ли он в SDK: фасад, `sdktest` только в тестах, версия SDK, CHANGELOG.
4. Подстановка «договор → основной»: порядок хуков `configureSettlementHooks` → `ApplyContractPriceType` → `BeforeSave`, отказ 422 вместо тихой подмены, только при создании.
5. `contract_trade.BeforeWrite`: все ветки, чтение сохранённого значения только для помеченного вида цен, запуск при импорте и при записи договора без поля.
6. Неизменность валюты вида цен с учётом `cat_contracts__trade`; миграция и `Down`.
7. Документация и версии (`SDK 5.2.0`, `trade 3.1.0`, `automotive` на `3.0.0`).
