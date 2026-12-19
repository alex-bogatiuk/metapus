# Ревью Lead, цикл 1

Gates: первый прогон красный (lint ST1011); после возврата Sol и пересмотра D (раунд 2) — зелёные, покрытие изменённых строк полное (`coverage-r1.txt`).

## Матрица критериев — открыты все тесты
- A1 `TestEntityActionUIPublishesOnlyRenderedPlacements`: точное сравнение байтов и отказ `UnmarshalStrict` на `listRow` — с полем `ListRow` тест падал бы на обоих утверждениях. ✓
- A2 `http-contracts -check` зелёный, `listRow` ушёл из TS и Zod. ✓
- B2 `postContext` подменяет документ в `pairDoc.CanPost` через контекст запроса; recorder читает сохранённое состояние, подмена не проходит через `GetByID` и `ValidateInTransaction` (N2). HTTP-кейс разбит на подтесты. ✓
- C1 `TestAttributesScanPreservesNumbers`: 23 значащие цифры, байты `Value()` сверяются точно, `nil`/`""`/`[]byte{}` очищают карту. ✓
- D1 `TestDurationHasNoDefaultJSONForm`: ошибка в обе стороны, секунды `int64` round-trip, `json:"-"` пропускается при чтении. ✓
- D2 pgx-кодек и подключение тенанта: запись и чтение `time.Duration` дают ошибку, секунды проходят. ✓
- D3/D4 `TestDurationFieldsStayOutOfJSON`: фикстура покрывает указатель, срез, массив, ключ и значение map, generic с одним и несколькими аргументами, встроенные поля, `format:` — нарушение; `json:"-"`, неэкспортируемое, `func`, `chan`, структура без тегов — нет. Маркеры ищутся по всему основному модулю. ✓
- D5 `TestNetworkPolicyIsNotAJSONModel`: отсутствие тегов проверено рефлексией, маршалинг падает. ✓

## Изменённые функции целиком
- `Engine.PostStored`: удалены только before/after-циклы; импорты `security`, `tx` больше не нужны; `PostHook` описан как валидатор в транзакции — верно, он теперь только тип `ValidateInTransaction`.
- `internal/core/json`: `defaultOpts` пустой `JoinOptions()`; маркера `formatTagOption` больше нет.
- Документация: `posting-engine.md` §2 п.1, п.8 и абзац о `ValidateInTransaction`; `json-contracts.md` §1; CHANGELOG 10.0.0 — четыре пункта. Остатков `OnBeforePost`, `ListRow`, геттеров, `наносекунд` в `docs`, `pkg`, `internal`, `configurations`, `cmd` нет (`grep`).

## Замечания
- (nit) Поиск маркеров в D4 — по байтам исходника, а не по AST: ловит и упоминание в комментарии. Строже, чем нужно, и это допустимо; оставить.

Блокеров и major нет.
