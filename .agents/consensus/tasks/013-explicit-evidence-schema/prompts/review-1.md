# Задача 013, ревью, цикл 1

Проверь реализацию спецификации `.agents/consensus/tasks/013-explicit-evidence-schema/spec.md` (статус agreed; обсуждение — `design-discussion.md`).

Материал:
- diff: `.agents/consensus/tasks/013-explicit-evidence-schema/diff-r1.patch` (новые файлы включены);
- отчёт Sol: `.agents/consensus/tasks/013-explicit-evidence-schema/sol-r1.md`;
- непокрытые изменённые строки: `.agents/consensus/tasks/013-explicit-evidence-schema/coverage-r1.txt` (если есть);
- рабочее дерево содержит изменения — читай файлы целиком, где нужно.

Оцени:
1. Каждый критерий приёмки 1–13: доказывает ли названный тест утверждение (открой тест), нет ли вакуумных проверок.
2. Полноту: остался ли production-путь, где `BlockchainEvent` без версии/вида доходит до верификатора, `EconomicsHash`, `ValidateEvent` или сохранения; верно ли `ExpectedAccountingTransfer` берёт трассу из inbox; не ломает ли `expectedInboxTransfer` (теперь из payload) receipt intake.
3. `saveVerification`: SQL и ветвление по семейству, отсутствие новых блокировок.
4. Изменения фикстур и перевод тестов на изолированные базы (отступления в отчёте Sol): не ослаблены ли проверки сценариев.
5. Документация и комментарии платформы.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, ….
