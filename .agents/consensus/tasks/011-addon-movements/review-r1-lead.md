# 011 — ревью Lead, цикл 1

Gates r1 зелёные (build, vet, arch, tests, lint, contracts, integration). Покрытие: 36 из 280 изменённых строк без покрытия. `AddOnHTTPContracts` и `PlatformHTTPContractBundles` проверяет `http-contracts -check` в отдельном процессе. Остальное — низкоуровневые `Install` и ветки ошибок.

Матрица Sol сверена с тестами: критерии 1–11 закрыты.
- `newMovementOrder(..., true)` — создание с проведением; `assertPosted` сверяет `lineId` строки части с записью сведений.
- Критерии 6 (FLS) и 9 (`Up → Down → Up`, нет FK) — на месте.

Проверено и не является дефектом: `line_id` добавленной части и строк базы присваиваются до проведения (`auto_added_part.go:312`, `auto_part_extension.go:284`, `auto_dto.go:475`), поэтому создание с проведением даёт верный `recommendation_line_id`.

## Замечания

| # | Важность | Файл | Суть | Предложение |
|---|---|---|---|---|
| L1 | major | `internal/domain/posting/engine.go:141`, `routes_documents.go:39-42` | `InstallPlanningVisitor` берёт первый visitor и молча отбрасывает остальные. Сервер ставит `PostingModules` до `InstallRegisters`. Модуль, вызвавший `accumulation.Install` или `information.Install` (они есть в `pkg/sdk`), поставит пустой `Visitor{}`. Тогда источники надстройки и проверка владельца молча выключатся | Вторая установка с другим набором источников и владельцев — паника при сборке. Установка от реестра идёт до `PostingModules`. Тест: `Install` до `InstallRegisters` и наоборот |
| L2 | nit | `internal/domain/registers/information/register.go:301-306` | Низкоуровневый `information.Install` не покрыт | Тест на один visitor при `accumulation.Install` + `information.Install` |
| L3 | nit | вопрос Sol | `recorder_version` у регистров сведений | Не в срезе: у контракта `information.Recorder` версии нет, перепроведение заменяет записи по регистратору |
