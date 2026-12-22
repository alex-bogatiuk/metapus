Проведи независимое ревью задачи `.agents/consensus/tasks/042-lsfusion-mechanisms/spec.md`.

Материалы:
- план: `platform-master/implementation_plan.md` — читай целиком;
- diff реализации от HEAD: `.agents/consensus/tasks/042-lsfusion-mechanisms/diff-r1-backend.patch` и `diff-r1-frontend.patch` там же; рабочее дерево содержит то же самое, изменённые функции читай целиком в файлах;
- документы: `docs/systems/` (transactions, posting-engine, document-sequences, reporting-system, printing-system, auth-security, related-documents, document-statuses, dashboard-widgets), `.agents/rules/GLOBAL.md`, скиллы из твоей роли;
- приостановленная задача `.agents/consensus/tasks/027-open-items/` (spec и design-discussion): те же взаиморасчёты по документам, уже обсуждались;
- первоисточники для сравнения, если нужны: `platform-master/server/src/main/`, `platform-master/mycompany-master/src/main/lsfusion/`.

Отчёта исполнителя нет: матрицу «критерий → тест» из 15 строк построй сам, непокрытый критерий — замечание. Автопроверки (сборка, тесты, линтер) Lead гоняет отдельно.

Оцени обе стороны:
1. Решения плана. Для замечания о плане ставь `cause: spec_gap` или `design_change`, в `file` — `platform-master/implementation_plan.md:<строка>`. Включи сюда и вопрос «нужно ли это вообще сейчас»: лишний механизм — тоже замечание (`scope`).
2. Реализацию. Расхождение с планом или дефект — `cause: executor_error`, в `file` — `путь:строка`.

Ищи прежде всего то, что ломает деньги, остатки, закрытие месяца, безопасность и слои. В `acceptance_criterion` — номер из таблицы spec. В `remark` опиши сценарий «вход → неверный результат», в `fix` — конкретное исправление. Мелочи объединяй. В `summary` — общий вердикт, порядок и нарезка на коммитируемые срезы, что из плана сейчас не брать.
