Реализуй `.agents/consensus/tasks/006-migration-history-cleanup/spec.md`.

- Интеграционный тест критерия 7 назови с префиксом `TestCreateKeyless`, критерия 5 — с префиксом `TestRunMarks`: их ищут строки файла `integration` задачи.
- Файлы в `.agents/` не трогай — их правит Lead (`gates`, `patterns.md` скилла). Если что-то из них нужно, напиши в отчёте.
- В отчёте: матрица «критерий → тест → результат»; найденные `INSERT … SELECT` в Up с решением по каждому (п. 4); различия содержимого в каждой паре переименованных миграций (критерий 13); выбранные тесты `integration_repo`/`crypto_integration_repo`.
