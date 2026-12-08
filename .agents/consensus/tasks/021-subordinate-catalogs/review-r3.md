# 021 — ревью, цикл 3

Gates: зелёные (`gates-r3.log`; первая попытка красная — `gates-r3-fail1.log`) · Интеграционные: `TestSubordinateCatalog.*` зелёные · E2E: полный прогон crypto зелёный · Покрытие: `coverage-r3.txt` (818 / 134) · Diff: `diff-r3.patch` (дельта: `diff-r3-delta.patch`) · Ревью Lead: `review-r3-lead.md` · Astra: нет (лимит Codex; ревью по просьбе пользователя провёл Lead)

**Отступление от регламента.** В цикле 3 Lead и доработал код вместо Sol, и провёл ревью вместо Astra, оба раза по просьбе пользователя. Независимого второго взгляда на дельту цикла 3 нет. Код цикла 1–2 и замечания A36–A44 прошли ревью Astra в циклах 1–2.

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestSubordinateDeclarationRejectsMisuse` (`explicit_*`), `explicit_dtos_require_owner` | да |
| 2 | `TestSubordinateMetadata`, `owner_filter_fls` | да |
| 3 | `TestSubordinateCatalogWrites`, `explicit_dtos_require_owner` (неизвестное поле) | да |
| 4 | `TestSubordinateCatalogDeletionMark`: `repository_advisory_lock_and_business_check/*`, `budget_bounds_successful_attempt`, `restore_prior_lock_timeout/*`, `import_hook_and_fresh_snapshot_after_retry/*` | да. Порядок предварительных блокировок не глобальный (L8), сейчас это недостижимо |
| 5 | `TestSubordinateCatalogImport`: `owner_access_checked_on_every_row`, `mark_and_reissue_code_between_match_and_update` | да |
| 6 | `subordinate-catalogs.spec.ts` | да |
| 7 | архитектурные, `TestSubordinateCatalogSDKStack` | да |

Замечания цикла 2 (A36–A44, L5) закрыты, см. `review-r3-lead.md`. Мутации A36, A37 и A38 валят свои тесты (`sol-r3.md`).

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| L8 | lead | minor | spec_gap | `internal/infrastructure/http/v1/catalog_ownership.go` (`newCatalogOwnership`) | Предварительные блокировки идут в порядке «корень, затем ключи». Два каскада с разными корнями могут взять две блокировки в обратном порядке. Взаимоблокировки нет (оба ждут ≤ S < D), но возможны повторные столкновения до 409. Порядок задало решение Lead в цикле 2 | Принято. Правка в одну строку: сортировать все ключи, плюс одна фраза в `transactions.md`. Можно сделать до коммита, если пользователь согласен |
| L9 | lead | nit | executor_error | `handlers/catalog.go`, `catalog_ownership.go`, `catalog_repo/integration.go` | Не покрыты: ошибка `ValidateStruct` при валидном владельце, паника об общем DTO, проверка при компиляции, что репозитории интеграций реализуют порт. `CryptoRPCEndpointRepo` берёт ту же блокировку конфигурации без порта, но владельцем не объявлен | Записано без доработки |

## Итог
На доработку: — · L8 исправлен Lead до коммита по решению пользователя (`branchTypes`, тест `TestBranchTypesShareOneOrder`, gates r4 зелёные, `diff-r4-delta.patch`) · Записано без доработки: L9 · Статус: approved
