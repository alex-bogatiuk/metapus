# 014 — ревью Lead, цикл 1

Gates r1 зелёные (build, vet, vet-integ, arch, tests, lint, contracts, integration, e2e). `coverage-r1.txt` для переноса бессмыслен: новыми считаются все строки 1125 перемещённых файлов.

## Матрица критериев
| # | Проверка Lead | Итог |
|---|---|---|
| 1 | `git ls-files internal/configuration/crypto` пуст; `test ! -e` — каталога нет; в новом корне 1125 файлов; `git -c diff.renameLimit=0 diff -M35% --name-status HEAD tree-r1`: 1125 `R`, 66 `M`, ни одного `A`/`D` | ок |
| 2 | `git grep` по отслеживаемым + `grep -rn` по новому (неотслеживаемому) корню — старого пути нет. Скиллы и `cyber-baseline.md` правил Lead: патч Sol для скиллов прочитан и применён, `cyber-baseline` — замена пути | ок |
| 3 | Прочитал `configurations_test.go`, `crypto_storage_test.go`, `sdk_boundary_test.go`, `configuration_boundary_test.go`, `crypto_worker/architecture_test.go`. Пробы: `mkdir configurations/zz-probe internal/configuration/zz-probe` → оба подтеста `TestEveryConfigurationIsClassified` красные; после удаления — зелёный | ок |
| 4–6 | gates: tests, integration (3 строки через раннер), contracts, e2e `public-checkout.spec.ts` зелёные; отчёт Sol: 19/19 обязательных тестов, путевые тесты PASS без SKIP | ок |
| 7 | README, `configuration-layers.md`, `extension-api.md`, скиллы: раскладка безусловная, ссылки на `configurations/crypto` | ок |

## Замечания
- **L1 (minor, pre_existing).** Платформенный тест `internal/infrastructure/storage/postgres/migration/crypto_contract_test.go` читает `configurations/crypto/content/seed.go` по пути. `TestPlatformTestsDoNotImportConfiguration` ловит только импорты, поэтому платформа знает файл конфигурации. Это не от среза (было и раньше), путь лишь пересчитан. Вне среза.
- **L2 (minor).** `crypto_worker/architecture_test.go` держит путь импорта `infrastructurePkg` строковым литералом. Существование каталогов проверяется относительно (`../blockchain/tron`), поэтому при следующем переносе каталоги найдутся, а префикс устареет, и тест позеленеет вхолостую. Сейчас это ловит `git grep` критерия 2, и в будущем — архитектурный `TestEveryConfigurationIsClassified` (перенос всё равно меняет `repositoryConfigurations`). Без доработки.
- **L3 (nit).** `var sdkConfigurations = repositoryConfigurations` — лишнее имя; можно обходить `repositoryConfigurations` напрямую.
