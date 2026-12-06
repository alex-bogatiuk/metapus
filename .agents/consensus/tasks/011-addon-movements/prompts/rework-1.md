Ревью цикла 1 задачи `.agents/consensus/tasks/011-addon-movements` вернуло доработку. Сведение — `.agents/consensus/tasks/011-addon-movements/review-r1.md`, полные замечания архитектора — `neon-review-1.json` (поле `fix` у каждого).

Исправь:
1. **N1 (major).** Visitor реестра (`InstallRegisters`) заменяет visitor по умолчанию, который ставят низкоуровневые `accumulation.Install`/`information.Install`. Повторный `InstallRegisters` на том же движке — паника. Низкоуровневые `Install` после реестрового visitor его не трогают. В `routes_documents.go` установка от реестра идёт до `PostingModules`; порядок `movementProviders` сохрани. Тесты: `information.Install` или `accumulation.Install` до и после `InstallRegisters` — источник надстройки вызывается; оба низкоуровневых без реестра — один сбор (это и покрытие `information.Install`).
2. **N2 (major).** Регистр надстройки скрывается fail-closed (пустая карта) только у документов чужого слоя (база, платформа). Собственный документ надстройки пользуется своим `MovementSources()`, а явный `.Sources` к нему дополняет карту. Запоминай слой документа при регистрации. `addOnMovementColumns` берёт спецификацию через `validateMovementSource`. Тесты: собственный документ надстройки с `MovementSourceProvider` и её регистром под политикой; регистр надстройки у документа базы без `.Sources`.
3. **N3 (minor).** Явный флаг ограничения в `Movements` вместо проверки непустого `addOn`; `NewVisitor` паникует при пустом `Owner` или `nil` `Generate`.
4. **N4 (minor).** `TestAddOnsDoNotWriteBaseRegisters`: объявления ниже по файлу (множество посещённых вместо сравнения позиций), пакетные переменные из других файлов того же пакета, переприсваивания `=`. Добавь эти случаи в синтетический подтест. Остаёмся на `go/parser`.
5. **N5 (minor).** Повторный `.Sources` того же регистра сливает колонки. Поправь комментарии `Sources` и `RegisterExtension`: для `AddMovements` документ и регистры из `.Sources` регистрируются раньше источника.
6. **N6 (nit).** Устаревшие фразы: `docs/automotive/architecture.md:264`, `docs/automotive/README.md:15`, `pkg/sdk/registry/registry.go:106`.

`recorder_version` у регистров сведений не добавляй.

Стадия MVP: без слоёв совместимости. `.agents/` не трогай, кроме файла `integration` задачи. Прогони проверки из spec и интеграционные строки. Закончи отчётом в прежнем формате: что исправлено по каждому пункту, тесты, изменённые файлы, отступления.
