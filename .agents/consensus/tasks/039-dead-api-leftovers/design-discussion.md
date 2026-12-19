# 039 — обсуждение проектирования

## Черновик
`spec.md`, статус draft. Позиции Lead: A — удалить `ListRow`; B — удалить `OnBeforePost`/`OnAfterPost`; C — удалить одиннадцать методов `Attributes`; D — оставить глобальный `FormatDurationAsNano`.

## Раунд 1 — Neon (`neon-design-1.json`, agree_with_changes)

Neon согласен удалить A, B, C; по D против сохранения глобального флага.

| # | Важность | Суть | Решение Lead |
|---|---|---|---|
| N2 | major | B2: зафиксировать схему переписывания двух тестов; `ValidateInTransaction` вызывается после `planningVisitor` (паника), подмена в `GetByID` обесценит «unsaved line» | **Принято.** Проверено чтением `engine.go:321,335,397`: порядок такой, как пишет Neon. В spec — подмена через `pairDoc.CanPost` с перехватчиком в `pairFixture`, запреты обоих путей, критерий B2 уточнён |
| N3 | minor | Неточности в описании замен: `Post` не вызывает `HookRegistry`; `tx.OnCommit` требует активной транзакции; не все регистрации крипто с `WithOutboxEvents` | **Принято.** Проверено: `document_service.go:402–421`, `repository.go:122–136`, `tx/commit.go:26–30`, `document_registrations.go:145` (`CryptoNetworkOperationRegistration` без outbox). Раздел B переписан, `posting-engine.md:100,107` — в документации среза |
| N4 | minor | Удалить и `BaseEntity.GetAttribute`/`SetAttribute`, поправить комментарий `pkg/sdk/entity/entity.go:67` | **Принято.** `grep`: `GetAttribute` — 0 вызовов, `SetAttribute` — один тест `rpc_configuration_integration_test.go:42` |
| N5 | minor | A1 проходит и с полем `ListRow` (`omitzero`); C1 — уточнить round-trip и граничные входы | **Принято.** A1: `UnmarshalStrict({"listRow":true})` — ошибка. C1: `[]byte`/`string`, точность в байтах `Value()`, `nil`/`""`/`[]byte{}` |
| N1 | major | D: убрать глобальный `FormatDurationAsNano`, формат объявляет поле, AST-тест | **Принято** после опыта. Флаг убран в worktree, `go test -short ./...` и интеграционные `./configurations/crypto/... ./internal/infrastructure/http/v1/... ./internal/infrastructure/storage/postgres/... ./internal/bootstrap/... ./cmd/crypto-server/...` (82 пакета ok): падают только `TestDurationEncodesAsNanoseconds`, `TestRegisterJSONCodecsUsesProductV2Semantics`, `TestConnectTenantBindsTheTenantDatabase` (`json: cannot marshal from Go time.Duration within "/wait": no default representation`) и ранее красный `TestRegisterImportComponentRejectsDisabledOption`. Посылка Lead «существующий API-контракт» неверна. Четыре поля крипто — `format:iso8601`. AST-тест уточнён: проверяются структуры с хотя бы одним json-тегом, включая неразмеченные поля `Duration` в них |

## Решение
Все возражения раунда 1 приняты, несогласованных `blocker`/`major` нет, второй раунд не нужен. Итог: удалить A (`ListRow`), B (`OnBeforePost`/`OnAfterPost`), C (одиннадцать методов `Attributes` и `BaseEntity.GetAttribute`/`SetAttribute`), D (глобальный флаг длительностей; формат объявляет поле, архитектурный тест). `spec.md` — agreed.

## Пересмотр D после цикла 1
Gates цикла 1 красные только по линтеру (ST1011, `WaitSec`), но ревью Lead нашло blocker в постановке: в Go 1.27 опции `format:` в `encoding/json/v2` нет (go.dev/issue/79071, `options_format.go:9–60`, `arshal_default.go:1132,1310`). Sol включил её подделкой внутреннего маркера `ExperimentalSupportFormatTag`. Раунд 1 этого не учёл ни у Lead, ни у Neon. Новая редакция D: без флага, без `format:`, длительность пересекает JSON только явным числом с единицей, `time.Duration` в JSON-структуре — только `json:"-"`.

## Раунд 2 — Neon (`neon-design-2.json`, agree_with_changes)
Neon принимает отказ от `format:` и решения по N1–N5 (`responses_to_lead`: все accept). Свой тип `types.Seconds` не нужен — нет потребителя.

| # | Важность | Суть | Решение Lead |
|---|---|---|---|
| N6 | major | Не `json:"-"` на четырёх полях, а снять все json-теги у трёх несериализуемых структур: случайная сериализация должна падать, а не терять длительности | **Принято.** Проверено `grep`: `crypto.NetworkPolicy`, `ExternalResourcePolicy`, `ExternalResourceCapabilities` не маршалятся нигде (в `cryptodto/merchant_network_policy.go:15` — другой тип `merchant.NetworkPolicy`). Уточнение Lead: `NetworkRuntimeStatus` теги сохраняет — его читают из JSONB (`crypto_repo/network_policy.go:131–143`); `NetworkPolicyState` и `FeeFundingPolicy` не трогаем. Критерий D5 |
| N7 | minor | D3: только экспортируемые поля; рекурсивный обход типа (массивы, ключи map, generic) | **Принято** |
| N8 | minor | D4: запрет маркеров по всему основному модулю | **Принято**, D4 — подтест архитектурного теста |

## Решение (раунд 2)
Несогласованных `blocker`/`major` нет. `spec.md` — agreed. Sol получает лог gates цикла 1 и пересмотренный раздел D.
