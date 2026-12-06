# 012 — ревью Lead, цикл 1 (до чтения Neon)

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestMovementSetKeepsMovementsByRegister` | да: нулевое значение и конструктор, порядок ключей, защитная копия `Registers()`, замена, шесть видов пустых значений, опустевший набор → `nil` |
| 2 | `TestNewEngineHasNoBuiltInRegisters` | да: проведение и перепроведение, точный `Registers()`, пустой сбор (регистр без движений) — `nil`, recorder получает `nil` |
| 3 | `TestEngineRefusesADuplicateVisitor` | да: пять путей установки, точный текст паники, другое имя — без паники |
| 4 | `TestAddOnSourcesAreCollectedOnce` | да: через `Engine.Post` с `Install` и `InstallRegistryPlanningVisitor`; порядок источников и строки в хранилище по ключам |
| 5 | `TestVisitorWithoutMovementsLeavesTheSetEmpty` | да: все пять сочетаний, `Registers()` точно |
| 6 | интеграционные | да: `integration-r1.log` зелёный по всем семи строкам |
| 7 | `TestCompatible`, тесты версии конфигураций, `stack_test` | да |
| 8 | `git grep` | частично: шаблон `CryptoBalanceMovements\(` из спецификации ловит действующий `GenerateCryptoBalanceMovements` — ошибка шаблона Lead; два совпадения в `patterns.md` — песочница Sol не пускает в `.agents/skills` |

## Код целиком
- `engine.go`: `MovementSet`, `emptyMovements`, `AddVisitor`, оба `Install…PlanningVisitor`, `checkAdditionalVisitorName`. Обход проверки: планирующий слот проверяется против `e.visitors`, а `AddVisitor` — против `e.visitors` и слота; замена слота реестром после default — законна (одно место вызова). Обхода нет.
- Потребители: крипто-recorder при отсутствии ключа возвращают `nil` до приведения типа; раньше пустой срез доходил до `RecordMovements` — запись пустого набора, тот же итог. `custody_loss_recognition_integration_test` «очищает» регистр пустым срезом — теперь ключ удаляется, утверждения теста те же, тест зелёный.
- Правки линтера в интеграционных тестах (`extension_integration_test.go`, `merchant_credit…`, `platform_funding…`, `worker_role…`): конверсии типов вместо литералов, явный `_ =`, без изменения утверждений. Удалённый `native_funding_history_integration_test.go` содержал только неиспользуемый тип — мёртвый код.

## Замечания
| # | Важность | Что |
|---|---|---|
| L1 | nit | `InstallDefaultPlanningVisitor`: ранний выход на `nil` (engine.go:175-176) не покрыт; вызывающих с `nil` нет, защита от `nil.Name()` — оставить |
| L2 | nit | `emptyMovements`, ветка `default` (engine.go:92) не покрыта: значение не-коллекция хранится как есть — так в спецификации; тест не обязателен |
| L3 | minor | `.agents/skills/metapus-architecture/references/patterns.md:137-138` — старые имена; правит Lead (песочница Sol) |
| L4 | nit | шаблон `git grep` в спецификации: `CryptoBalanceMovements\(` → `\bCryptoBalanceMovements\(`; `tooling_gap` Lead |
