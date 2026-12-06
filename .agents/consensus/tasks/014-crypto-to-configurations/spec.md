# 014 — Перенос крипто в `configurations/crypto`

> План: `.agents/consensus/tasks/010-command-boundaries/spec.md#что-не-входит` (группа 6, третий срез) · Статус: agreed

## Зачем
Базовая конфигурация крипто лежит в `internal/configuration/crypto`, торговля — в `configurations/trade`. Это две раскладки для одного слоя. Комментарий в `internal/architecture/configurations_test.go` объясняет исключение тем, что «на крипто нет надстроек». Но Go закрывает `internal/` для других модулей, поэтому крипто нельзя вынести в свой репозиторий и нельзя построить на ней надстройку, не переставив её. При этом крипто уже берёт из платформы только `pkg/sdk` (`TestSDKConfigurationsUseOnlyThePublicAPI` зелёный), так что перенос механический. После него у всех баз одна раскладка, а `internal/` снова целиком принадлежит платформе.

## Что входит
- `git mv internal/configuration/crypto configurations/crypto`: все 1125 отслеживаемых файлов, из них 1106 `.go` и 19 прочих (`static/payment.html`, `testdata/**`). После переноса `git ls-files internal/configuration/crypto` пуст. Оставшийся неотслеживаемый мусор (`infrastructure/crypto/.DS_Store`) и пустые каталоги удаляются: каталога `internal/configuration/crypto` на диске нет.
- Путь импорта меняется на `github.com/alex-bogatiuk/metapus/configurations/crypto/...` везде: в самой крипто, в `cmd/*` (16 команд), в `internal/architecture`. Строковые литералы путей импорта (не только `import`) — тоже.
- Архитектурные тесты:
  - в `repositoryConfigurations` у крипто путь `configurations/crypto`; комментарий «crypto … stays in internal/» удалить;
  - `crypto_storage_test.go` берёт корень крипто и путь импорта из `configurationNamed("crypto")` (`dir`, `pkg()`), а не из захардкоженных строк и `filepath.Join(internalRoot, "configuration", "crypto", …)`. Каждый корень обхода посетил ≥1 рабочий `.go`-файл. Ветка `/outbound_repo/` в `TestPostgresAdaptersDoNotDependOnCryptoWorker` имеет свой счётчик. Каталоги запрещённых префиксов (`infrastructure/crypto_worker`, `infrastructure/blockchain`, `infrastructure/crypto`) существуют (`os.Stat`);
  - `crypto_worker/architecture_test.go` (`TestGenericOrchestrationDoesNotImportFamilyAdapters`, внутри крипто): префиксы `forbidden` на новом пути. Несуществующие каталоги `ton` и `solana` убрать из списка, для оставшихся проверить существование. Проверить `len(targets) > 0`;
  - **новый** `TestEveryConfigurationIsClassified` по образцу `TestEveryCommandIsClassified`:
    - (a) у каждой записи `repositoryConfigurations` `dir == "configurations/" + name`;
    - (b) множество подкаталогов `configurations/` совпадает с `repositoryConfigurations`;
    - (c) подкаталоги `internal/configuration/` — только `none` и `configurationtest`;
  - `sdkConfigurations` строится из `repositoryConfigurations`, а не отдельным списком: все конфигурации репозитория — на публичном API;
  - per-configuration обходы в `sdk_boundary_test.go`, `configuration_boundary_test.go` и `dependencies_test.go` проверяют, что для каждой конфигурации посещён ≥1 `.go`-файл. В `TestInnerPackagesDoNotTransitivelyDependOnAdapters` проверяется, что каждый существующий `<dir>/domain` и `<dir>/application` попал в граф.
- Тесты крипто с относительными путями до файлов репозитория пересчитываются. Пути от корня репозитория (`api/`, `deployments/`, `artifact.Path`) теряют один `..`. Пути внутрь платформы сохраняют число `..` и получают сегмент `internal/`, потому что раньше крипто лежала внутри `internal/`, а теперь `configurations/` — его сосед. Известные места:
  - `content/http_contract_generated_test.go`: `../../../..` → `../../..`; `../../../infrastructure/http/v1/dto/*.go` → `../../../internal/infrastructure/http/v1/dto/*.go`;
  - `content/movement_refs_test.go`: `filepath.Join(configurationRoot, "..", "..", "domain", "registers")` → `…, "..", "..", "internal", "domain", "registers")`;
  - `infrastructure/storage/postgres/crypto_document_repo/expire_lock_order_test.go`: относительный путь внутри корня, не меняется, но проверить;
  - `crypto_repo/worker_role_integration_test.go`: `deployments/postgres/worker-role-tenant.sql`;
  - `cryptohandlers/merchant_invoice_test.go`: `api/openapi/merchant-v1.yaml`;
  - `domain/crypto/public_events_test.go`, `domain/crypto/webhook_contract_test.go`: `api/fixtures/...`;
  - `domain/crypto/cryptointegrations/catalog_test.go`.

  Sol проверяет все `runtime.Caller`, `os.ReadFile`, `filepath.Glob`, `os.Open` с путём вне каталога пакета, а не только этот список.
- Шапки-комментарии с устаревшим путём (`// internal/configuration/crypto/...` в первой строке тестов) удалить.
- `frontend/tests/public-checkout.spec.ts`: путь к `static/payment.html`.
- Текстовые ссылки на старый путь в живых документах и инструментах. Полный список даёт `git grep -n 'internal/configuration/crypto'` за вычетом исторических записей (см. «Что не входит»):
  - `README.md`, `docs/**`, `cmd/scaffold/templates/README.md.tmpl`;
  - `.agents/skills/**`, `.agents/consensus/cyber-baseline.md`;
  - комментарии в `internal/infrastructure/reporting/compiler/security_test.go`, `internal/architecture/configuration_storage_test.go`, `pkg/sdk/sdk.go`. В `pkg/sdk/sdk.go` список эталонных конфигураций привести к фактическим каталогам: `configurations/trade`, `configurations/automotive`, `configurations/crypto`.
  - Ссылки в Markdown на каталог (`../../internal/configuration/crypto`) должны вести в существующий путь.

## Что не входит
- Изменения поведения, API, схемы, имён пакетов и типов. Переносится только каталог.
- Миграции остаются в `db/configuration/crypto`, фронтенд — в `frontend/configuration/crypto`: там уже раскладка «по конфигурации».
- Исторические записи консенсуса не переписываются: `.agents/consensus/tasks/**`, `.agents/consensus/plans/**`, `.agents/consensus/remarks.jsonl`, `summary.jsonl`. Они описывают код на момент задачи.
- Копия скилла `metapus-architecture` в плагине вне репозитория: её обновляет пользователь. В репозитории обновляется `.agents/skills/metapus-architecture`.
- Тесты `content/http_contract_generated_test.go` и `content/movement_refs_test.go` читают исходники платформы по пути (`internal/infrastructure/http/v1/dto`, `internal/domain/registers`). Это чтение файла, а не импорт, и граница его не запрещает. Путь пересчитывается, сам приём не меняется.
- Каталог `.claude/worktrees/**` (рабочие деревья других сессий) не трогается. Go его не собирает (каталог начинается с точки), а массовая замена должна его исключать.

## Решения
- **Куда.** `configurations/crypto` — рядом с `trade` по правилу «база, на которой может строиться надстройка, живёт в `configurations/`» (`configurations_test.go`, скилл, раздел 1). Крипто — самостоятельная база. Отдельный корень вроде `configurations/base/crypto` отвергнут: у торговли такого уровня нет.
- **Одно перемещение `git mv` в отдельном срезе.** Перенос не смешивается с правками кода, чтобы `git log --follow` и blame шли через переименование: в коммите файлы должны распознаваться как rename. Содержимое `.go`-файлов меняется только в строках импорта, путях к файлам и устаревших шапках.
- **Архитектурные тесты берут путь из `repositoryConfigurations`.** Так следующий перенос не оставит тест, который обходит несуществующий каталог и зеленеет вхолостую. По той же причине обход обязан найти файлы.
- **Раскладка закреплена тестом.** Правило «конфигурации — в `configurations/`, `internal/configuration` — платформа» без теста держалось бы на памяти. Неучтённый каталог `configurations/<имя>` молча обошёл бы все граничные тесты. Поэтому классификация каталогов проверяется так же, как классификация команд.
- **Один компилируемый коммит.** Два коммита (сначала чистый `git mv`, потом импорты) дали бы R100 всем файлам, но оставили бы несобираемый промежуточный коммит и сломали бы `git bisect`. Rename-детект проверяется с `-M35%`: у четырёх файлов-алиасов (`crypto_worker/custody_store.go`, `native_funding_store.go`, `activation_workflow_store.go`, `cryptodto/aml_balance.go`) строка импорта — около половины файла.
- **`pkg/sdk` и его версия не меняются.** Публичный API тот же. `APIVersion` крипто прежний.
- **Отвергнуто: оставить алиас-пакеты по старому пути.** Это слой совместимости, а на стадии MVP их не делаем: внешних потребителей у `internal/` нет и быть не может.

## Сквозные механизмы платформы

| Механизм | Влияние среза |
|---|---|
| Модель данных, миграции трёх историй (`db/migrations/README.md`), существующие данные и объекты без новых строк | Не затрагивает: миграции остаются в `db/configuration/crypto` и встраиваются тем же пакетом. Схема не меняется, `TestRunAllFreshCryptoLifecycleSchema` подтверждает |
| HTTP API: тела запросов и ответов, пропуск поля / `null` / пустое значение, сгенерированные контракты фронта (`http-contracts`) | Не затрагивает: маршруты и DTO те же. `go run ./cmd/http-contracts -check` не должен найти различий; `artifact.Path` — пути от корня репозитория во фронтенд, они не меняются |
| Формы и списки фронта: отображение, очистка значения, черновики форм | Не затрагивает: фронтенд не меняется, кроме пути к файлу в e2e-тесте `public-checkout.spec.ts` |
| Права: роли, FLS (политики полей), RLS (`auth-security.md`) | Не затрагивает: регистрация прав и политик идёт через те же функции конфигурации |
| Фильтры, поиск в списке, `isNull`/`isNotNull` (`filtering.md`) | Не затрагивает: код не меняется |
| Поиск ссылок и связанные документы (`related-documents.md`) | Не затрагивает: код не меняется |
| Удаление помеченных: план удаления, блокировки, циклы ссылок (`marked-deletion.md`) | Не затрагивает: код не меняется; в документе меняется только путь |
| Загрузка и выгрузка XLSX (`data-import.md`) | Не затрагивает: код не меняется |
| Проведение, перепроведение, отмена проведения, регистры (`posting-engine.md`) | Не затрагивает: модули проведения регистрируются тем же `content`. Имена Go-пакетов не меняются; меняется путь импорта, а он нигде не хранится в БД |
| Хуки, outbox, автоматизации, уведомления (`automation-engine.md`, `realtime-notifications.md`) | Не затрагивает: типы событий outbox — строки, а не пути пакетов |
| Отчёты и дерево полей (`reporting-system.md`) | Не затрагивает: наборы данных регистрируются тем же `content`; в документе меняется путь |
| Печатные формы (`printing-system.md`) | Не затрагивает: печатная форма инвойса использует платформенный `printing.TableTemplate`. Единственный `go:embed` в крипто — `cryptohttp/static/payment.html` (страница оплаты), он переезжает вместе с пакетом (`payment_page_test.go`) |
| Транзакции и конкурентная запись: версия объекта, блокировки (`transactions.md`) | Не затрагивает: код не меняется |
| Многоарендность (`multi-tenancy.md`) | Не затрагивает: код не меняется |
| `pkg/sdk`: публичный API и его версия | Не затрагивает: API и `APIVersion` прежние. Меняется только комментарий пакета `sdk` (список эталонных конфигураций), записи в CHANGELOG нет |

## Файлы
| Файл | Что |
|---|---|
| `internal/configuration/crypto/**` → `configurations/crypto/**` | перенос `git mv`; импорты, относительные пути в тестах, шапки |
| `cmd/aml-*`, `cmd/crypto-*`, `cmd/http-contracts`, `cmd/integration-config`, `cmd/integration-test`, `cmd/public-test-bootstrap` | изменить: импорты |
| `internal/architecture/configurations_test.go`, `crypto_storage_test.go`, `configuration_storage_test.go`, `sdk_boundary_test.go`, `configuration_boundary_test.go`, `dependencies_test.go` | изменить: путь, тесты от `repositoryConfigurations`, непустой обход, `sdkConfigurations` из `repositoryConfigurations` |
| `internal/architecture/configuration_commands_test.go` или новый файл | новый тест `TestEveryConfigurationIsClassified` |
| `configurations/crypto/infrastructure/crypto_worker/architecture_test.go` | изменить: префиксы, существующие каталоги, `len(targets) > 0` |
| `internal/infrastructure/reporting/compiler/security_test.go`, `pkg/sdk/sdk.go` | изменить: комментарии |
| `frontend/tests/public-checkout.spec.ts` | изменить: путь |
| `README.md`, `docs/**`, `cmd/scaffold/templates/README.md.tmpl`, `.agents/skills/**`, `.agents/consensus/cyber-baseline.md` | изменить: путь |

## Критерии приёмки

| # | Критерий | Тест (пакет · имя) | Что именно утверждает тест |
|---|---|---|---|
| 1 | Крипто целиком лежит в `configurations/crypto`, в `internal/configuration` её нет, файлы перенесены как переименования | проверка Lead: `git ls-files internal/configuration/crypto` пуст; `test ! -e internal/configuration/crypto`; `git ls-files configurations/crypto \| wc -l` = 1125; после `git add -A` — `git -c diff.renameLimit=0 diff --cached -M35% --name-status HEAD` | все 1125 файлов — `R`, ни одного `D`/`A` под старым/новым корнем |
| 2 | Старый путь не встречается нигде, кроме исторических записей | проверка Lead: `git grep -n 'internal/configuration/crypto' -- ':!.agents/consensus/tasks' ':!.agents/consensus/plans' ':!.agents/consensus/remarks.jsonl'` | вывод пуст |
| 3 | Архитектурные тесты проверяют крипто на новом месте и не зеленеют вхолостую | `./internal/architecture` · все тесты, в т.ч. новый `TestEveryConfigurationIsClassified`; `./configurations/crypto/infrastructure/crypto_worker` · `TestGenericOrchestrationDoesNotImportFamilyAdapters` | пути крипто взяты из `repositoryConfigurations`; каждый обход и ветка `/outbound_repo/` посетили ≥1 файл; каталоги запрещённых префиксов существуют; `sdkConfigurations` = все конфигурации; классификация (a)–(c). Проверка Lead: (i) пустой существующий каталог вместо корня крипто — тесты красные на `NotZero`; (ii) лишний каталог `configurations/x` — красный `TestEveryConfigurationIsClassified`; (iii) каталог `internal/configuration/x` — красный |
| 4 | Тесты крипто с путями к файлам репозитория находят файлы | `go test -short -v` по пакетам `content`, `cryptohandlers`, `cryptohttp` (`payment_page_test.go`), `domain/crypto`, `cryptointegrations`, `crypto_document_repo` (`expire_lock_order_test.go`) | все `--- PASS`, ни одного `--- SKIP` у тестов, читающих файлы по пути |
| 5 | Поведение не изменилось: короткие и интеграционные тесты зелёные | `go test -short ./...`; `go run ./cmd/integration-test -v` по строкам `integration`; проверка Lead: `go test -tags=integration -list '^Test' ./...` содержит все 19 обязательных тестов из `cmd/integration-test/main.go` | всё зелёное, включая `crypto_repo`, `crypto_worker`, `cmd/public-test-bootstrap`, `TestRunAllFreshCryptoLifecycleSchema`; `TestWorkerDatabaseRoleDeniesWhatTheWorkerMustNotTouch` — `--- PASS`, не `SKIP` (`TestTRC20SweepReserveLiveAcceptance` вправе пропуститься без live-окружения) |
| 6 | Контракты HTTP и фронтенд не изменились | `go run ./cmd/http-contracts -check`; `make check-configurations`; e2e `tests/public-checkout.spec.ts` | генератор не меняет файлов; проверки конфигураций зелёные; e2e читает `payment.html` по новому пути и проходит |
| 7 | Ссылки в документах ведут в существующие пути, описания раскладки актуальны | проверка Lead: каждая Markdown-ссылка на `configurations/crypto/...` в изменённых документах разрешается в существующий путь; места из «Документации» без буквальной строки старого пути исправлены | несуществующих целей нет |

## Проверки
```bash
go build ./... && go vet ./... && go vet -tags integration ./...
go test -short ./...
golangci-lint run ./configurations/crypto/... ./cmd/... ./internal/architecture/...
go run ./cmd/http-contracts -check
make check-configurations
```

Интеграционные тесты (файл `integration` задачи, его запускают gates). Только через раннер: он готовит `METAPUS_TEST_DATABASE_DSN` и `METAPUS_TEST_MIGRATION_DSN`:
```bash
METAPUS_TEST_ADMIN_DSN=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable \
  go run ./cmd/integration-test -v <аргументы из integration>
```

## Документация
- Безусловное правило «база — в `configurations/`» без оговорки «если на ней строятся надстройки»: `docs/systems/configuration-layers.md` (таблица слоёв и строка ≈47), `.agents/skills/metapus-architecture/SKILL.md` (карта системы, раздел 1, строка ≈56), `references/boundaries.md` (≈50). Строки «крипто живёт в `internal/`», «на ней надстроек нет, живёт в internal/» удаляются.
- `README.md` (≈141 «configuration/ — none и crypto», ≈143 список `configurations/`), `docs/systems/extension-api.md` (≈164 «internal/configuration/<имя>/»): раскладка по факту.
- `.agents/consensus/cyber-baseline.md`: путь. Файл исключён из snapshot (`consensus_excludes`), Lead проверяет его через `git diff` отдельно.
- Остальные документы: только замена пути.
