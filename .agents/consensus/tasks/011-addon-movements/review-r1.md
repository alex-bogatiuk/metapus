# 011 — ревью, цикл 1 (сведение)

Gates r1 зелёные. Neon: `rework` (2 major, 3 minor, 1 nit). Lead: 1 major (совпал с N1), 2 nit. Все замечания Neon приняты.

| # | Важность | Нашли | Решение |
|---|---|---|---|
| N1 (= L1) | major | neon, lead | принято. Visitor реестра заменяет visitor по умолчанию от низкоуровневых `Install`. Повторный `InstallRegisters` на том же движке — паника. В `routes_documents.go` установка от реестра идёт до `PostingModules`. Тесты: `information.Install`/`accumulation.Install` до и после `InstallRegisters`, оба низкоуровневых без реестра (закрывает L2) |
| N2 | major | neon | принято. Регистр надстройки скрывается fail-closed только у документов чужого слоя. Собственный документ надстройки пользуется своим `MovementSources()`, а явный `.Sources` к нему дополняет карту. `addOnMovementColumns` берёт спецификацию через проверку. Тесты на оба случая |
| N3 | minor | neon | принято: явный флаг ограничения в `Movements`; `NewVisitor` отказывает при пустом `Owner` или `nil` `Generate` |
| N4 | minor | neon | принято: тест учитывает объявления ниже по файлу, другие файлы пакета и переприсваивания; синтетические случаи |
| N5 | minor | neon | принято: повторный `.Sources` того же регистра сливает колонки; комментарии `Sources` и `RegisterExtension` |
| N6 | nit | neon | принято: три устаревшие фразы |
| L3 | nit | lead | вопрос Sol о `recorder_version`: не нужно, записи сведений заменяются по регистратору (Neon согласен) |
