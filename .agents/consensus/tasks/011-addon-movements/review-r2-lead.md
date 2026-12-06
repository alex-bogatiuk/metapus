# Ревью r2 — Lead (до чтения Neon)

Материал: `diff-r2-delta.patch` (16 файлов задачи), `sol-r2.md`. Из дельты и полного diff убраны файлы, которые правила другая сессия в том же рабочем дереве между 13:24 и 13:28, пока Sol ждал лимита: `frontend/*`, `internal/bootstrap/worker/worker.go`, `internal/domain/viewpolicy/*`, `internal/infrastructure/automation/*`, `docs/systems/automation-engine.md`. К задаче 011 они не относятся и в её коммит не входят.

## Проверка замечаний r1

- **N1 / L1 — закрыто.** `InstallDefaultPlanningVisitor` (первый выигрывает) и `InstallRegistryPlanningVisitor` (заменяет default, повтор — паника, `nil` резервирует установку). `routes_documents` ставит реестр до `PostingModules`, порядок провайдеров прежний. Порядок рекордеров изменился (реестр раньше модулей), но у trade модуль `settlementPosting` рекордеров не ставит, у crypto реестровых регистров нет — поведение не меняется. Условие установки visitor сменилось с `len(info) != 0` на «есть сведения в режиме Recorder»: независимым регистрам сведений visitor не нужен — верно.
- **N2 — закрыто.** `documentOwners` для `RegisterDocument` и `RegisterCustomDocument`; fail-closed пустая карта только для документа чужого слоя. Для собственного документа надстройки: без `.Sources` запись в `AddOnMovementSources` не создаётся и действует `MovementSources()` документа; с `.Sources` — копия `MovementSources` плюс явные пути (`maps.Copy` + `slices.Concat`, исходные срезы не мутируются). `addOnMovementColumns` идёт через `validateMovementSource`.
- **N3 — закрыто.** Флаг `restricted`, `NewVisitor` паникует на пустом `Owner` / `nil Generate`.
- **N4 — закрыто.** Сбор по пакету (dir+name), пакетные переменные из соседних файлов, `=` и `:=`, visited-множество. Параметры функций и поля структур не трассируются — допустимо: тест консервативен как статическая граница, основная защита — `registerOwnershipViolation` в рантайме.
- **N5 — закрыто.** Повторный `.Sources` дополняет колонки; комментарии `Sources`/`RegisterExtension` исправлены.
- **N6 — закрыто.** README, architecture, SDK-комментарий обновлены.

## Новые замечания

Нет `blocker`/`major`/`minor`.

- **L4 (nit).** `addOnMovementColumns` вызывает `validateMovementSource` для каждой пары «документ × источник» при построении метаданных — повторная проверка O(D×S) на старте. Сейчас источников единицы; не требует правки.
