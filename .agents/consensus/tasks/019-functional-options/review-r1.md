# 019 — ревью, цикл 1

Gates: зелёные · Интеграционные: зелёные (`integration-r1.log`) · Покрытие: `coverage-r1.txt` (364 строки, 37 без покрытия — ветки ошибок БД и обёртки SDK) · Diff: `diff-r1.patch` · Ревью Lead: `review-r1-lead.md` · Neon: `neon-review-1.json` (approve)

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestNewOptionRejectsMisuse`, `TestOptionDeclarationRejectsMisuse` | да |
| 2 | `TestEntityOptionMustBeDeclared` | да |
| 3 | `TestEffective` | да |
| 4 | `TestServiceSet` | да; Lead добавил устаревшую строку при выключенном родителе, ребёнка по умолчанию включённого и `Enabled` с неизвестным ключом (N2) |
| 5 | `TestFunctionalOptionGatesCreation` | частично до правки: тестовые хуки с приоритетом 0 не доказывали `math.MinInt` (N1). Lead перевёл их на `-100`; опыт: при приоритете хука опции 0 тест падает «Should be zero, but was 1» |
| 6 | `TestFunctionalOptionAPI` | да; Lead сдвинул `updated_at` назад перед повтором (N8) |
| 7 | `TestOptionWritesSerialize` | да |
| 8 | `TestStackDeclaresOptions` | да |
| 9 | `TestPlatformServiceRoutesHaveWireContracts`, `TestEntitiesSummaryCarriesOption` | да |
| 10 | версия схемы, контракт миграций, `TestCompatible`, `TestSDKIsAFacade` | да; в gates не было пакета миграций (N5 — исправлен `bin/gates`) |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| N1 | neon | minor | spec_gap | `cmd/scaffold/options_integration_test.go` | приоритет хука опции не доказан тестом | исправил Lead, проверено опытом |
| N2 | neon | minor | executor_error | `internal/domain/options/service_test.go` | три регрессионных кейса | исправил Lead |
| N3 | neon | minor | executor_error | `internal/infrastructure/http/contracts/system.go` | имя `DtoOptionResponse` в контрактах фронта | исправил Lead: `Response[dto.OptionResponse]("OptionResponse")`, контракты перегенерированы |
| N4 | neon | minor | executor_error | `internal/infrastructure/http/v1/auto_import.go` | разные условия публичности ошибки строки в `importRowFailure` и `rowMessage` | исправил Lead: общий `publicRowError`, тест `TestImportRowFailureShowsOnlyClientErrors` |
| N5 | neon | minor | tooling_gap | `.agents/consensus/bin/gates` | при изменении `db/**/*.sql` пакеты миграций не тестировались | исправил Lead в `bin/gates`; `-coverpkg` для фасадов SDK — не стал: обёртки в одну строку |
| N6 (L1) | lead, neon | nit | executor_error | `routes_system.go:223` | doc-комментарий не над своей функцией | исправил Lead |
| N7 | neon | nit | executor_error | `internal/infrastructure/http/v1/options.go:110` | неиспользуемый `events`, сырой nil-dereference при `Build` до регистрации | исправил Lead: параметр убран, паника с ключом |
| N8 | neon | nit | executor_error | `cmd/scaffold/options_integration_test.go:369` | `updated_at` сравнивался без сдвига | исправил Lead |
| L2 | lead | nit | — | `internal/domain/options/service.go` | подавленный ребёнок пишет событие `from=false,to=false` | по спецификации, без изменений |

## Итог
На доработку Sol: — · Исправил Lead: N1–N8 · Статус: approved (после согласия пользователя на коммит)
