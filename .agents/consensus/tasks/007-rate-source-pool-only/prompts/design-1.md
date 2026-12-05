# Задача 007, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/007-rate-source-pool-only/spec.md`: у источника курсов (CoinGecko) убираем собственный ключ `api_key`. Ключ остаётся только в пуле аккаунтов интеграций. Вместе с ключом уходят инструменты его переноса в пул.

Контекст. Стадия MVP: клиентов и стенда нет, базы пересоздаются. Слои совместимости, переходные миграции и инструменты переноса запрещены: `.agents/rules/GLOBAL.md` §0, `docs/reference/development-rules.md` §0. Задачи 005 и 006 так же правили платформенные миграции на месте.

Прочитай:
- `internal/domain/catalogs/rate_source/`, `internal/infrastructure/http/v1/dto/rate_source.go`, `internal/infrastructure/storage/postgres/catalog_repo/rate_source.go`, `rate_source_keys.go`;
- `internal/infrastructure/rate_feed/worker.go`, `coingecko.go`, `internal/infrastructure/integrations/profiles/coingecko.go`, `internal/infrastructure/integrations/http` (транспорт);
- `internal/infrastructure/storage/postgres/register_repo/exchange_rate.go`, `internal/domain/registers/exchange_rate/model.go`;
- `internal/configuration/crypto/infrastructure/storage/postgres/crypto_integration_repo/import.go`, `cmd/integration-config/main.go`;
- `pkg/sdk/postgres/catalog_repo/catalog_repo.go`, `internal/architecture/sdk_boundary_test.go:235`;
- `db/migrations/00004_platform.sql` (таблица `cat_rate_sources`), `internal/bootstrap/seed/seed.go` (сид источников), `internal/platformcontent/catalogs.go`;
- `frontend/components/exchange-rates/`, `frontend/tests/exchange-rates.spec.ts`;
- документы из раздела «Документация» спецификации.

Оцени:
1. Полноту. Не осталось ли других путей ключа источника: сиды, XLSX, отчёты, черновики форм, аудит, политики полей, демо-данные, `sdktest`.
2. Решение «без пула — проблема `integration_pool_missing` в воркере, а не обязательность пула». Подумай о сиде и порядке настройки.
3. Решения по стражу границы, по записи в SDK 4.0.0 без смены версии и по отказу на сопоставление `rateSource:` в импорте.
4. Критерии приёмки: докажут ли названные тесты своё утверждение и не пропущено ли состояние.
5. Раздел «Что не входит»: не прячется ли там то, что должно войти.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, …
