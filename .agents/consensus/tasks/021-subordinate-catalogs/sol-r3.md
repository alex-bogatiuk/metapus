# Доработка цикла 3 (rework-2)

**Исполнитель.** Sol начал доработку и остановился на лимите Codex, отчёта не оставил. По просьбе пользователя доработку закончил Lead. От Sol остались код A36–A41 и L5, а также тесты A38–A41. Lead проверил этот код, исправил тесты, которые не проходили, написал тесты A36, A37, A42, A43, A44 и L5 и обновил документацию. Роли исполнителя и автора ревью в этом цикле совпадают, поэтому независимое ревью целиком за Astra.

## Сделано

| Замечание | Что изменено | Тест |
|---|---|---|
| A36 | Порт `domain.DeletionMarkPreLocker` (`PreLockDeletionMark`), алиас в `pkg/sdk/domain`. `catalogOwnership.PreLockBranch` берёт блокировки поддерева: корень, затем типы в порядке ключей. Это происходит после `LockHierarchy` и до строк, в той же попытке и под тем же срезом. Порт реализуют `IntegrationAccountRepo` и `IntegrationPoolRepo` (`LockIntegrationConfiguration`); `ExtendedRepository` его пересылает | `repository_advisory_lock_and_business_check/cascade_takes_repository_lock_before_rows`: на барьере после предварительной блокировки PID каскада держит advisory-блокировку и не держит строк моделей и комплектаций. Запись ждёт именно эту блокировку (`scaffoldImportWait`), затем получает 409 по версии, каскад проходит. `writer_holding_repository_lock_first`: каскад получает 55P03 на предварительной блокировке без строк, запись проходит, каскад повторяет попытку. Мутация: без `PreLockBranch` первый тест падает |
| A37 | В `markOwnedBranch` после успешной попытки, до освобождения точки сохранения, проверяются отмена и дедлайн. Исчерпанный бюджет даёт откат и 409 без деталей | `budget_bounds_successful_attempt`: хук выполняет короткие `pg_sleep(0.15)` суммарно 10,2 с. Ответ 409 без деталей, ветвь и журнал не изменились. Мутация: без проверки тест падает |
| A38 | При попадании в кэш `resolveImportOwner` вызывает `AuthorizeOwnerRead` | `owner_access_checked_on_every_row`: UUID, код и наименование × RLS и CEL. Барьер после обновления первой строки; другая сессия меняет владельца так, что RLS или CEL его скрывает. Вторая строка получает `INVALID_OWNER`, первая откатывается. Мутация: без проверки варианты кода и наименования падают |
| A39 | Проверка после `GetByID` включает `IsDeletionMarked()` | `mark_and_reissue_code_between_match_and_update`: барьер после сопоставления, пометка модели и выдача её кода новой модели. Ошибка строки 409 `Code`, откат файла, обе модели не изменились |
| A40 | `contracts.LookupJSONField` использует проекцию полей генератора: тип и обязательность в направлении контракта. `checkOwnerContracts` требует `id.ID` во всех трёх DTO и обязательность во входных (вместе с `OptionalRequest` маршрута). Фикстура `SubordinateBadgeWrite` получила `binding:"required"` | `TestSubordinateDeclarationRejectsMisuse/explicit_*`: отсутствие, необязательность (в том числе через встроенный указатель), другой тип. `explicit_dtos_require_owner` сверяет сгенерированные TS-тип и zod-схему трёх DTO |
| A41 | `bindCatalogJSON` декодирует тело один раз строгим декодером (`jsoncodec.DecodeRequest`), затем проверяет поле владельца по индексу и вызывает валидатор. Ошибки отображаются так же, как в `BindJSON`: общий `bindError` | `explicit_dtos_require_owner`: пять пустых или неверных форм `ownerId` для POST и PUT, неизвестное поле при валидном владельце даёт 400 без деталей |
| A42 | — | `import_hook_and_fresh_snapshot_after_retry/*`: в начале первого `NOWAIT` первой попытки держатель исключительной блокировки иерархии марок не держит ни одной строки марок (`pg_locks`). Загрузчик потом берёт разделяемую блокировку марки (хук `LockCatalogShared` вызывается один раз, файл загружен) |
| A43 | — | `restore_prior_lock_timeout` проверяет верхние границы среза и `2S < D`, а после успеха — точное восстановление. `hook_lock_retries_and_drops_commit_callbacks`: хук комплектации берёт `LockCatalogWithTimeout`, который держит другая сессия, и регистрирует `tx.OnCommit`. 55P03 распознаётся через хук и `ErrCatalogBusy`, хук вызывается не меньше двух раз, обратный вызов — ровно один и после фиксации, событие одно |
| A44 | S = min(200 мс, ⌊(D − 1)/2⌋, остаток бюджета, прежнее значение) | `restore_prior_lock_timeout`: D = 1 с, 70 мс и 3 мс |
| L5 | При D < 3 мс — `apperror.NewInternal` с текстом настройки в причине | `restore_prior_lock_timeout/deadlock_timeout_too_small`: код `INTERNAL_ERROR`, пометки нет |

Исправленные тесты Sol:
- `owner_access_checked_on_every_row`: загрузке нужно право `create`; правило CEL — запрещающее, поэтому `!=`;
- `explicit_dtos_require_owner`: искать схему по `Schema: `;
- `transfer_commits_during_old_owner_retry`: каскад теперь получает 55P03 на предварительной блокировке репозитория моделей, а не на строке.

Документация:
- `transactions.md`: порядок захвата, срез, бюджет успешной попытки, граница гарантии для конкурента и описание `DeletionMarkPreLocker`;
- `subordinate-catalogs.md`, `data-import.md` — те же изменения кратко;
- `docs/sdk/CHANGELOG.md` 5.6.0 — `DeletionMarkPreLocker`.

## Проверки
- `go run ./cmd/integration-test -run '^(TestSubordinateCatalog.*)$' ./cmd/scaffold/` — прошли.
- Мутации A36, A37 и A38 — тесты падают.
- Gates r3: первая попытка красная (`gates-r3-fail1.log`): неверный случай «необязательный DTO» в unit-тесте (`entity.Owned` уже обязателен) и нехватка места при сборке. Исправлено типом `optionalOwner`; панике о DTO, общем для запроса и ответа, дано отдельное сообщение. Итог — `gates-r3.log`.
