# 001 — ревью Lead, цикл 2

Написано до ревью Neon. Gates r2 зелёные (включая lint-fe и unit-fe), интеграционные r2 зелёные (`integration-r2.log`, `TestExtensionReferences` и `/import` PASS). Diff r2 против r1 — только N1, N4 и сгенерированный `frontend/next-env.d.ts`.

## Проверка доработки
- **N1 — закрыт.** `writeError` в ветке FK сам извлекает `*pgconn.PgError` через `errors.As`; при неудаче возвращает `INVALID_REFERENCE` без `details.field`, без разыменования. `table_test.go` покрывает именованный FK (поле из `Detail`), типовой FK без `Detail` (поле из имени ограничения) и обёрнутую текстовую ошибку 23503 (без деталей, без паники). `require.ErrorIs` подтверждает сохранение причины.
- **N4 — закрыт.** `PlanDeletion` выполняется, пока проведённый документ ссылается на бренд через расширение: бренд `DeletionBlocked`/`BlockLiveReference`, три ссылки `brandId` (два справочника и документ), `BlockedBy` — документ с `SourcePosted = true`. Затем отмена проведения, повторная запись ссылки, пометка документа и `DeleteMarked` по четырём объектам — `Deleted = 4`. Путь `ownerColumn = id` и `h.posted` теперь проверен; сценарий очистки через `repost` с `brandId: null` сохранён.

## Замечания
Нет замечаний blocker/major/minor.

- nit (не записываю): `|| fkErr == nil` избыточно после успешного `errors.As`, вреда нет.

## Перед коммитом
`frontend/next-env.d.ts` — артефакт `next dev` (путь `.next/dev/types`), к задаче не относится; в коммит не включать.

Вердикт: **approve**.
