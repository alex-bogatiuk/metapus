# 014 — ревью, цикл 1 (сводное)

Gates r1: зелёные (build, vet, arch, tests, lint, contracts, integration — 3 строки через раннер, e2e). Покрытие для переноса неинформативно.
Neon: `approve`, blocker/major нет. Lead: blocker/major нет.

| # | Автор | Тяжесть | Суть | Решение |
|---|---|---|---|---|
| N1 | neon | minor | `TestInternalLayerDependenciesPointInward` выходит по `os.IsNotExist` до `NotZero`: на пустой конфигурации или опечатке `domains/` тест слоёв зеленеет; то же в `TestInnerPackagesDoNotTransitivelyDependOnAdapters` | Принято как замечание, без доработки: пустой корень ловят 12 соседних тестов пакета и `TestEveryConfigurationIsClassified`. При следующей правке `dependencies_test.go` — счётчик на конфигурацию |
| N2 = L2 | neon, lead | minor | `infrastructurePkg` в `crypto_worker/architecture_test.go` — литерал при относительном `os.Stat` | Без доработки: перенос меняет `repositoryConfigurations`, устаревший литерал ловит `git grep`. Кандидат — вывод из `reflect.TypeFor[…]().PkgPath()` |
| N3 | neon | minor (tooling_gap) | `gates:138` — `printf \| grep -q` под `pipefail` даёт SIGPIPE на длинном `$changed`, typecheck/lint-fe/unit-fe тихо пропущены | **Исправлено Lead в gates** (here-string). Пропущенные проверки выполнены вручную, см. ниже |
| N4 | neon | minor | Новый тест не упомянут в скилле, `boundaries.md`, `extension-api.md`; `GLOBAL.md` не называет `configurations/` | **Исправлено Lead** (документы) |
| N5 | neon | pre_existing | `docs/guide/02-architecture.md`, `03-project-structure.md` описывают устаревшую раскладку | Вне среза |
| N6 = L1 | neon, lead | pre_existing | Платформенный `migration/crypto_contract_test.go` читает `configurations/crypto/content/seed.go` по пути | Вне среза: перенести крипто-контрактные тесты в крипто до выноса в свой репозиторий |
| L3 | lead | nit | `var sdkConfigurations = repositoryConfigurations` — лишнее имя | Оставлено |

Ручные проверки Lead (gates их не запускали): фронтенд tsc/lint/unit, полный `go test -short ./...`, `make check-configurations`, 19 обязательных интеграционных тестов в `-list`.

Принятых blocker/major нет → приёмка.
