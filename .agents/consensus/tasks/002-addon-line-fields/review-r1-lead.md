# 002 — ревью Lead, цикл 1

Написано до ревью Neon. Gates r1 зелёные после исправления отбора пакетов в gates (G1, `tooling_gap`). Интеграционные — 33 `PASS` (`integration-r1.log`). Покрытие: 58 из 628 изменённых строк без покрытия (`coverage-r1.txt`), всё — ветки ошибок и пустые части; ни одна не прячет логику критериев.

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestExtendPartRejects` | да |
| 2 | `TestDocumentLineExtension/create` | да, включая Go-сервис со строками без `LineID` |
| 3 | `…/update` | да: чужой `lineId` → новая строка, значение чужой строки не тронуто и не прочитано; `null` очищает и удаляет строку надстройки; `max` → 400; пропуск части |
| 4 | `…/posting` | да: счётчик `OnWriteLine` не растёт на post/unpost/пометке; `postImmediately`, `repost`, `PostAndSave` с `version > 1` пишут |
| 5 | `…/fieldPolicy` | да: `Key=stock`, `Field=goods`, без расширения шапки; 403 на изменение, перепроведение, новую строку в `PUT` и `POST` |
| 5a | `TestBasisMasksExtensions` | да: `Of` и `OfLine` в `fill` нулевые при скрытых полях |
| 6 | `…/rollback` | да: хук, `Validate`, `CHECK` (400 без поля), `UNIQUE` (409, `goods.requestedArticle`) |
| 7 | `…/deleteMarked` | да |
| 8 | `…/legacy` | да: 16 384 строки — две пачки |
| 9 | `…/filters`, `TestToFilterMetaSkipsLineExtensionColumns` | да |
| 10 | `TestGeneratorPartExtension`, `route-extensions.spec.ts`, `table-part-rows.spec.ts` | да |
| 11 | `TestCustomerOrderGoodsAutomotive`, `TestNormalizeRequestedArticle` | да |

## Прочитано целиком
`auto_part_extension.go`, `extended_parts.go`, `line_table.go`, `entity/extension.go`, `document_extension.go`, `basis.go`, `auto_registration.go` (порядок: хуки базы → `installExtensions` → `installPartExtensions`), `http-contracts.ts`. Проверено: ответные схемы генератора без `transform`/`default`, поэтому проверка ответа через `superRefine` не теряет преобразований; запасной `METAPUS_TEST_ADMIN_DSN` в `testsupport` только создаёт свежие базы.

## Замечания
| # | Важность | Причина | Файл | Замечание |
|---|---|---|---|---|
| L1 | minor | executor_error | `db/configuration/automotive/00003_automotive_customer_order_goods.sql` | Нет вводного комментария файла и `COMMENT ON COLUMN`, как в `00001`/`00002` |
| L2 | nit | executor_error | `internal/core/entity/extension.go:11-12` | Комментарий `Extensions` переформатирован в одну длинную строку |

Вердикт: **approve** (blocker/major нет).
