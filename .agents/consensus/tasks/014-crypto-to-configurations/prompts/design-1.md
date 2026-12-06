# Задача 014, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/014-crypto-to-configurations/spec.md`. Задача — третий срез группы 6: перенести базовую конфигурацию крипто из `internal/configuration/crypto` в `configurations/crypto` (`git mv`), обновить импорты, архитектурные тесты, относительные пути в тестах и документацию, ничего не меняя в поведении.

Контекст. Стадия MVP: клиентов и production-данных нет, слоёв совместимости не делаем (`.agents/rules/GLOBAL.md` §0). Крипто уже импортирует из платформы только `pkg/sdk`.

Прочитай:
- `internal/architecture/configurations_test.go`, `sdk_boundary_test.go`, `crypto_storage_test.go`, `configuration_storage_test.go`, `configuration_commands_test.go`, `dependencies_test.go` (как тесты находят корни конфигураций и платформу; что сломается или станет вхолостую зелёным после переноса);
- `docs/systems/configuration-layers.md`, `.agents/skills/metapus-architecture/SKILL.md`;
- тесты крипто с путями к файлам репозитория: `internal/configuration/crypto/content/http_contract_generated_test.go`, `content/movement_refs_test.go`, `domain/crypto/public_events_test.go`, `domain/crypto/webhook_contract_test.go`, `domain/crypto/cryptointegrations/catalog_test.go`, `infrastructure/storage/postgres/crypto_repo/worker_role_integration_test.go`, `infrastructure/http/cryptohttp/cryptohandlers/merchant_invoice_test.go`;
- `cmd/integration-test/main.go`, `cmd/http-contracts/main.go`, `frontend/tests/public-checkout.spec.ts`;
- встраивание: `go:embed` в крипто (`cryptohttp/payment_page.go` и др.) и пакет миграций `db/configuration/crypto`.

Оцени:
1. Полноту: что ещё зависит от расположения крипто — пути в тестах, `go:embed`, генераторы (`http-contracts`, `cmd/scaffold`), Docker/compose/стенд, скрипты, линтер, gates консенсуса (`.agents/consensus/bin/gates`), фронтенд-проверки границы (`frontend/tests/unit/configuration-boundary.spec.ts`), классификация `internal/` как платформы в архитектурных тестах.
2. Не станет ли какой-то архитектурный тест после переноса вхолостую зелёным (обход несуществующего каталога, префикс `internal/` как признак платформы, списки исключений) и достаточно ли требования «обход посетил ≥1 файл».
3. Решение одним `git mv` без правок кода и без алиасов по старому пути; что не переписываются исторические записи консенсуса.
4. Критерии приёмки: докажут ли проверки утверждения; чего не хватает.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, ….
