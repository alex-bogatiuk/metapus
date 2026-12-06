# 014 — обсуждение проектирования

## Раунд 1 (Neon, `neon-design-1.json`, verdict: agree_with_changes)

| # | Тяжесть | Суть | Решение Lead |
|---|---|---|---|
| N1 | major | `crypto_worker/architecture_test.go` держит 5 строковых префиксов старого пути и не проверяет `len(targets) > 0`; замена импортов их не тронет, тест позеленеет вхолостую | **Принято.** Проверил (`architecture_test.go:26-32`). Файл в «Что входит»: новые префиксы, `ton`/`solana` (каталогов нет) убраны, существование каталогов и `len(targets) > 0`. Критерий 3. Строки поймал бы и `git grep` критерия 2, но тест должен быть устойчив сам |
| N2 | major (tooling_gap) | «≥1 файл» мало: несуществующий корень и так ловит `WalkDir`; ветка `/outbound_repo/` прячется за соседями; устаревший префикс запрета не ловится; в `sdk_boundary`/`configuration_boundary`/`dependencies` счётчиков нет | **Принято.** Счётчик на корень и отдельно на `/outbound_repo/`, `os.Stat` каталогов запрещённых префиксов, `NotZero` на конфигурацию в трёх файлах, `domain`/`application` в графе. Проверка Lead в критерии 3 — на пустом существующем каталоге |
| N3 | major (tooling_gap) | Инвариант раскладки не закреплён: запись с `internal/` в `repositoryConfigurations`, неучтённый `configurations/<x>`, лишнее в `internal/configuration/`, ручной дубль `sdkConfigurations` | **Принято** целиком: `TestEveryConfigurationIsClassified` (a)–(c), `sdkConfigurations` из `repositoryConfigurations` |
| N4 | major | Критерий 1: 4 файла-алиаса < 50% схожести → D+A; `.DS_Store` оставит каталог; не учтены 19 не-Go файлов | **Принято.** Проверил: 1125 отслеживаемых, 19 не-Go, `.DS_Store` есть. Один компилируемый коммит (bisect) с проверкой `-M35%` и `diff.renameLimit=0`, удаление мусора, счёт 1125 |
| N5 | major | Команда интеграционных тестов без раннера (нет DATABASE/MIGRATION DSN); gates не гоняют `./...`; список 19 обязательных тестов проверяется только без аргументов; SKIP не виден; риск `-coverpkg` на ~99 пакетов | **Принято** (1)–(3): раннер в §Проверки, полный `go test -short ./...` и `make check-configurations`, `-v` и PASS-не-SKIP для путевых тестов и `TestWorkerDatabaseRoleDeniesWhatTheWorkerMustNotTouch`, `-list` 19 тестов — проверка Lead. (4) — наблюдение за первым прогоном gates; при сбое по памяти/времени — `tooling_gap` в gates, не Sol |
| N6 | minor | Пути внутрь платформы не теряют `..`, а получают сегмент `internal/`; пропущен `movement_refs_test.go` | **Принято.** Точные новые пути в «Что входит», оба теста в «Что не входит» |
| N7 | minor | Описания раскладки без буквальной строки (README:141,143, extension-api:164, правило «вне internal/» в трёх местах); `cyber-baseline.md` вне snapshot; 16 команд, не 14; печатные формы не через `go:embed`; лишний pathspec | **Принято** целиком: раздел «Документация», критерий 7, правки в спеке |

Несогласованных `blocker`/`major` нет. Статус spec → agreed.
