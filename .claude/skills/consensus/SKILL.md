---
name: consensus
description: >
  Ведёт задачу из плана Metapus по регламенту «Консенсус двух архитекторов»:
  Claude (главный архитектор) пишет спецификацию и согласует её с Neon
  (Gemini через Antigravity CLI), Sol (GPT через Codex CLI) реализует, оба
  архитектора ревьюят, замечания пишутся в .agents/consensus/. Используй,
  когда пользователь просит взять следующую задачу плана, продолжить задачу
  консенсуса, обсудить решение с Neon, отдать реализацию Sol или вызывает
  /consensus.
---

# Консенсус двух архитекторов — оркестратор

Ты — главный архитектор (Lead). Регламент — `.agents/consensus/protocol.md`, твоя роль — `.agents/consensus/roles/lead.md`. Прочитай оба перед началом. Для Go-кода загрузи скилл `metapus-architecture`.

Все пути ниже — от корня репозитория; `C=.agents/consensus`.

## Возобновление
Если есть задача со статусом не `approved`/`escalated` в `$C/tasks/*/state.json` — продолжи её с этапа из `state.json`. Иначе бери следующий пункт плана (раздел «Этапы» `docs/automotive/architecture.md`, если пользователь не назвал другое).

`state.json`:
```json
{"id":"001-slug","plan_ref":"docs/…#…","stage":"design|implement|gates|review|approved|escalated",
 "design_round":0,"review_cycle":0,"gates_failures":0,"status":"active","commit":null}
```
Обновляй его после каждого шага — от него зависит возобновление.

## Шаги

1. **Спецификация.** Изучи код и документы, создай `$C/tasks/<NNN>-<slug>/`, напиши черновик `spec.md` по `$C/templates/spec.md`. Срез — то, что можно закоммитить отдельно.
2. **Neon, раунд 1.** Напиши промпт в `prompts/design-1.md`: путь к `spec.md`, документы и код для чтения, просьба оценить по схеме. Запусти:
   ```bash
   $C/bin/neon $T design neon-design-1 $T/prompts/design-1.md $C/schemas/design-verdict.json
   ```
   Это долго (xhigh) — запускай в фоне (`run_in_background`) и жди уведомления.
3. **Ответ Lead.** В `design-discussion.md` — по каждому возражению: принято (что изменено в spec) / отклонено (почему). Если остались несогласованные `blocker`/`major` — раунд 2 (`design-2.md` с твоими ответами, тот же thread `design`, поле `responses_to_lead`). После раунда 2 решаешь ты. Запиши все возражения в `$C/remarks.jsonl` (`stage: design`). Статус spec → `agreed`.
4. **Sol.** Промпт `prompts/impl-1.md`: «Реализуй `<путь к spec.md>`», плюс ничего лишнего. Запусти в фоне:
   ```bash
   $C/bin/sol $T 1 $T/prompts/impl-1.md
   ```
5. **Gates.** `$C/bin/gates $T N`. Красное — верни Sol лог (`prompts/fix-gates-N.md`, тот же `bin/sol` с тем же N), запиши `author: gates` в журнал, `gates_failures++`. 3 подряд — `escalated`.
6. **Ревью.** `$C/bin/snapshot $T N` — пишет `diff-rN.patch` со всеми изменениями рабочего дерева, включая новые файлы.
   - Сначала **свои** замечания (не читая Neon), запиши их.
   - Затем Neon: thread `review-rN`, схема `review-verdict.json`, промпт — пути к spec и diff, отчёт Sol.
   - Сведи в `review-rN.md` по `$C/templates/review.md`. Отклонил `blocker`/`major` Neon — один раунд ответа в том же thread.
   - Всё — в `remarks.jsonl` (`stage: review`, `round: N`).
7. **Доработка или приёмка.** Есть принятые `blocker`/`major` → `prompts/rework-N.md` со списком, `bin/sol $T N+1 …`, затем снова 5–6. Лимит — 3 цикла, потом `escalated` и вопрос пользователю. Нет → проверь документацию, закоммить срез в `main` (без `.agents/consensus/tasks/*/logs`), `state.json`: `approved`, `commit`; строка в `$C/tasks/summary.jsonl`:
   ```json
   {"task":"001-slug","status":"approved","review_cycles":1,"gates_failures":0,
    "remarks":{"spec_gap":2,"executor_error":1,"design_change":0,"pre_existing":0},"neon_rejected":1}
   ```

## Правила
- Субагентов Neon и Sol не запускают — это обеспечивают `bin/neon` и `bin/sol`. Не меняй их флаги ради скорости.
- Работы Sol не коммить до приёмки. Не трогай рабочее дерево, пока Sol работает.
- Квоты: при `RESOURCE_EXHAUSTED` у Neon — запиши в `state.json`, скажи пользователю, когда сброс, и не обходи роль Neon молча.
- Пользователю после каждого этапа — одна-две строки: что решено, что дальше.
