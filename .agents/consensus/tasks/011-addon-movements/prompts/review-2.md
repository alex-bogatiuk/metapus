# Задача 011, ревью, цикл 2

Spec — `.agents/consensus/tasks/011-addon-movements/spec.md`. Сведение первого цикла — `review-r1.md`, твой вердикт — `neon-review-1.json`, задание доработки — `prompts/rework-1.md`. Отчёт Sol о доработке — `sol-r2.md` (материал для проверки, не истина).

Основной материал — `diff-r2-delta.patch` (изменения после первого цикла). Полный `diff-r2.patch` — для контекста. Плюс `gates-r2.log`, `integration-r2.log`, `coverage-r2.txt`.

В рабочем дереве есть правки другой работы, не относящейся к задаче: `frontend/*`, `internal/bootstrap/worker/worker.go`, `internal/domain/viewpolicy/*`, `internal/infrastructure/automation/*`, `docs/systems/automation-engine.md`. Из обоих патчей они убраны; не ревьюй их.

## Что проверить
1. Закрыты ли N1–N6 первого цикла по существу и доказывают ли это тесты (`TestRegistryPlanningVisitorTakesPrecedence`, `TestLowLevelRegisterInstallersSharePlanningVisitor`, `TestDocumentRoutesInstallRegistryBeforePostingModules`, `TestAddOnRegisterMovementPoliciesFollowDocumentOwnership`, `TestRepeatedSourcesMergeColumnDependencies`, `TestNewVisitorRejectsInvalidAddOnSources`, синтетический пример `TestAddOnsDoNotWriteBaseRegisters`).
2. N1: `InstallDefaultPlanningVisitor` / `InstallRegistryPlanningVisitor`, условие установки visitor в `InstallRegisters` (теперь — только сведения в режиме Recorder), смена порядка рекордеров реестра и `PostingModules`.
3. N2: `documentOwners`, `addOnMovementColumns(target, documentSources)` — собственный документ надстройки с `.Sources` и без, документ базы и платформы, документ, зарегистрированный через `RegisterCustomDocument`.
4. Не внесла ли доработка новых дефектов или регрессий.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, … заново для этого цикла.
Gates r2 перезапущены после fix-gates-2: Go-гейты зелёные, lint исправлен. unit-fe красный из-за чужой фронтенд-работы — не ревьюй её.
