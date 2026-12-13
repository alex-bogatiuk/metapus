Ревью цикла 2 задачи `.agents/consensus/tasks/025-trade-money/spec.md`.

Материалы:
- Твои замечания цикла 1 и решения по ним: `.agents/consensus/tasks/025-trade-money/review-r1.md`.
- Основное — дельта с прошлого цикла: `.agents/consensus/tasks/025-trade-money/diff-r2-delta.patch`. Полный diff для контекста: `diff-r2.patch`.
- Отчёт исполнителя: `sol-r2.md`. Это материал для проверки, а не истина.
- Изменённые строки без покрытия: `coverage-r2.txt`. Лог gates: `gates-r2.log` (все зелёные, браузер: 13 + 30 сценариев).

Проверь:
1. Исправлены ли N1–N5 и L1–L4 по существу, а не только в показанном сценарии. Главное — пересчёт сумм в `frontend/components/shared/auto-form.tsx`, `table-part-editor.tsx` и `hooks/useDocumentCurrency.ts`.
2. Не внесла ли доработка новых ошибок. Например: блокировка полей, пока масштаб неизвестен; определение замены черновика по `formData === formState.serverSnapshot` (см. `frontend/lib/form-draft.ts`); документы без валюты и без денежных полей; формы справочников.
3. Доказывают ли новые сценарии Playwright то, что заявлено: проверяют тело запроса, а не только экран.

Ответ — по схеме review-verdict. Для каждого замечания укажи файл и строку и опиши сценарий воспроизведения.
