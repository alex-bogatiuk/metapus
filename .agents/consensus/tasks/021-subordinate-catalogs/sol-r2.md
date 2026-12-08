## Сделано

| Замечание | Что изменено | Тест |
|---|---|---|
| A24 | В `owned_catalogs.go` и PostgreSQL-адаптере вся попытка каскада ограничена локальным `lock_timeout`. Ошибка `55P03` откатывает попытку, включая блокировки и журнал. Повтор идёт от корня в пределах 10 секунд, после успешной попытки прежний таймаут восстанавливается. | `TestSubordinateCatalogDeletionMark/restore_with_uncommitted_code_outside_branch`, `nowait_retry_budget`, `restore_prior_lock_timeout` |
| A25 | `LockHierarchy` перенесён внутрь точки сохранения перед строками ветви. | `TestSubordinateCatalogDeletionMark/import_hook_and_fresh_snapshot_after_retry/sub_make` |
| A26 | Ожидания внутри настроенных репозиториев и хуков входят в попытку каскада. | `TestSubordinateCatalogDeletionMark/repository_advisory_lock_and_business_check` |
| A27, L1 | `ExtendedRepository` пересылает `GetByOwnerCode` и `ExistsByOwnerCode`. Поиск по паре загружает реквизиты расширения. | `TestSubordinateCatalogWrites/extended_catalog_owner_code` |
| A28 | Импорт проверяет построчное право чтения при разрешении UUID, включая существующую пару. Для новой привязки сохраняется проверка под `FOR SHARE`. | `TestSubordinateCatalogImport/hidden_uuid_existing_pair_rolls_back_file`, `marked_owner_updates_by_uuid_code_and_name`; `TestSubordinateCatalogWrites/rls_uses_version_after_share_lock` |
| A29 | Перед обновлением импортёр сверяет прочитанную пару с результатом сопоставления. При расхождении возвращает ошибку строки и откатывает файл. | `TestSubordinateCatalogImport/transfer_between_match_and_update` |
| A30, L2 | Сопоставление требует FLS-чтение `owner_id` и `code`. | `TestSubordinateCatalogImport/match_by_code_owner_fls`; `TestSubordinateCatalogWrites/owner_filter_fls` |
| A31 | При закрытии реестра проверяются create, update и read DTO. Явный HTTP-обработчик проверяет обязательное значение `ownerId` перед маппингом. | `TestSubordinateDeclarationRejectsMisuse/explicit_missing_*`; `TestSubordinateCatalogWrites/explicit_dtos_require_owner` |
| A32 | Снятие пометки переводит 23505 индекса кода в 409 `code` и для справочника-владельца. | `TestSubordinateCatalogDeletionMark/restore_conflicting_root_code`, `restore_conflicting_code` |
| A33 | Фильтр владельца публикует поле и маршрут ссылки. Реальный ответ сравнивается с общей фикстурой Go и Playwright без `refFields`. | `TestSubordinateMetadata`; `subordinate-catalogs.spec.ts` |
| A34 | Preview получает ключ, таблицу и метку владельца, колонка объявляется ссылкой. | `TestSubordinateCatalogImport/owner_preview_reference` |
| A35 | Crypto Playwright запускает отдельный dev-сервер с контрактами фикстуры. Генерируемое приложение и Next dev lock лежат в отдельном каталоге. У обычного crypto-сервера свой порт и состав контрактов. | 9 сценариев `subordinate-catalogs.spec.ts` при работающем обычном сервере на 3000 и тестовом на 3101. Контрольная сумма обычного `app/configuration.ts` до и после совпала. |
| L3 | Проверены неизвестные код и наименование, а также совпадения в скрытом FLS коде и наименовании. | `TestSubordinateCatalogImport/unknown_and_fls_hidden_owner_lookup` |

Обновлены `docs/systems/transactions.md`, `subordinate-catalogs.md` и `data-import.md`. В документации описаны повторяемые хуки, локальный таймаут на попытку и проверка владельца при импорте.

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/infrastructure/http/v1` · `TestSubordinateDeclarationRejectsMisuse`; `./cmd/scaffold` · `TestSubordinateCatalogWrites/explicit_dtos_require_owner` | Паники для несовместимых объявлений, отсутствующего владельца и владельца-документа, зависимости базы от надстройки, циклов, подчинённой иерархии, отсутствия `RLSDimensionable` и отсутствующего поля в каждом явном DTO. Цепочка из трёх уровней с надстройкой собирается. Явные POST и PUT отклоняют пропуск, `null`, пустую строку и нулевой UUID. Валидные POST, PUT и GET возвращают точного владельца. |
| 2 | `./internal/infrastructure/http/v1` · `TestSubordinateMetadata`; `./cmd/scaffold` · `TestSubordinateCatalogWrites/find_references`, `code_series_transfer_and_filters`, `owner_filter_fls` | Метаданные и три сгенерированных DTO публикуют владельца. Проверены обязательность, тип ссылки, метка владельца, колонка `owner_id`, отборы `eq` и `in`, пустой результат `null` и все строки при `not_null`. Фильтр совпадает с браузерной фикстурой и не содержит вложенных полей. FLS убирает его из метаданных, запрещает GET с отбором и маскирует поле в GET без отбора. Поиск ссылок возвращает ID, тип источника и `ownerId`. |
| 3 | `./cmd/scaffold` · `TestSubordinateCatalogWrites` | POST и PUT проверены для всех четырёх пустых форм. Недоступный, отсутствующий владелец и группа дают одинаковый 422. Создание у помеченного отклоняется, сохранение у прежнего помеченного проходит. Проверены парный поиск, конфликт кода и переноса, общая серия и ручной следующий номер. Декоратор выдаёт серийные коды двум владельцам и возвращает точные ID и значения расширения. Перенос сохраняет связь комплектации с моделью. Барьеры подтверждают обе очередности обычной и серийной записи против пометки, перенос против нового владельца и отсутствие пометки у перенесённой ветви. RLS перечитывается после захвата в записи и импорте. |
| 4 | `./cmd/scaffold` · `TestSubordinateCatalogDeletionMark` | Проверены обе команды в трёх уровнях, ручная пометка, смешанные состояния, отсутствие прибавки версии и события при повторе, обратная обычная ссылка, отказы RBAC/RLS/CEL в обе стороны и корень с целевым флагом. Ошибка хука, созданный им потомок и конфликт кода у корня и потомка откатывают записи и журнал. Выбранная ветвь удаляется, живая модель блокирует марку. Гонки с `DeleteMarked` и импортом проверены в двух сессиях. Импорт берёт блокировку плоского справочника и отдельно иерархического корня, после повтора новые потомки получают по одному событию. `REPEATABLE READ` отклоняется до блокировок. По бюджету выходит 409 без деталей, прежний таймаут восстанавливается. Вне ветви проверены фиксация конкурента, его откат и запрос удерживаемой строки. Кастомный репозиторий сохраняет предметный отказ, а запись и каскад при обратном порядке блокировок завершаются без `40P01`. |
| 5 | `./cmd/scaffold` · `TestSubordinateCatalogImport` | Сопоставление различает модели с одним кодом у разных владельцев, обновляет точные ID и создаёт запись для другой пары. XLSX разрешает уникальные код и наименование. Неоднозначные значения, в том числе после CEL, неизвестные и скрытые FLS значения, пустой владелец и группа дают ошибку ячейки. UUID отсутствующего и недоступного владельцев дают одинаковую ошибку. RLS и CEL скрытого UUID откатывают файл даже при существующей паре, FLS даёт одинаковый dry-run отказ для существующей и отсутствующей пары, а конкурентный перенос не возвращается обратно. Доступную помеченную марку можно использовать для обновления по UUID, коду и названию, новая привязка отклоняется. Preview объявляет обязательную ссылку. |
| 6 | `frontend/tests/subordinate-catalogs.spec.ts` · 9 сценариев | Проверены секция с `ownerId eq`, состояния прав чтения и создания, FLS, выключенной, ожидающей загрузки и недоступной опции, отсутствие лишних запросов и подсказка новой карточки. Создание из A и B проверяет адрес, раздельные черновики, тело POST и восстановление правок A. Копирование сохраняет владельца. Список показывает колонку, отбирает строки владельца и возвращает обе строки при снятии отбора. |
| 7 | `./internal/architecture/...`; `frontend/tests/unit/configuration-boundary.spec.ts`; `./pkg/sdk/registry` · `TestSubordinateCatalogSDKStack` | Границы слоёв проходят. Потребитель использует SDK и сверяет маршруты стека с надстройкой и базы отдельно. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошли.
- `go test -short ./internal/architecture/... ./internal/core/entity/... ./internal/infrastructure/http/v1/... ./internal/domain/... ./internal/metadata/... ./pkg/sdk/...` — прошёл.
- `golangci-lint run ./internal/... ./pkg/... ./cmd/scaffold/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — прошёл.
- `go run ./cmd/integration-test -run '^(TestSubordinateCatalog.*)$' ./cmd/scaffold/` — прошёл на изолированном PostgreSQL.
- `make check-configurations` — прошёл для `none`, `crypto`, `trade` и `automotive`.
- `cd frontend && npm run test:unit && npx tsc --noEmit && npm run lint` — прошли, 249 юнит-тестов.
- Playwright crypto — 272 из 272, включая 9 сценариев среза. Playwright запускал тестовый сервер рядом с обычным crypto-сервером. Chromium работал в Linux-контейнере через loopback, чтобы сохранить доступ к Clipboard и Web Crypto.

## Отступления

- Нет. Протокол ожиданий из ревью заменяет прежнее отступление о проверке уникального индекса.

- Политика файловой системы отклонила запись в `.agents/consensus/tasks/021-subordinate-catalogs/sol-r2.md`. Отчёт сохранён как `sol-r2.md` в корне рабочего каталога.

## Вопросы к архитекторам

- Нет.
