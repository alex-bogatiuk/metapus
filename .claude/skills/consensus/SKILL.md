---
name: consensus
description: >
  Ведёт задачу из плана Metapus по регламенту «Консенсус двух архитекторов»
  в варианте трёх вендоров: Claude (главный архитектор) пишет спецификацию и
  согласует её с Neon (Gemini через Antigravity CLI), Sol (GPT через Codex
  CLI) реализует, оба архитектора ревьюят, замечания пишутся в
  .agents/consensus/. Используй, когда пользователь просит взять следующую
  задачу плана, продолжить задачу консенсуса, обсудить решение с Neon,
  отдать реализацию Sol или вызывает /consensus. Если пользователь назвал
  consensus-gpt, Astra или вариант двух вендоров — это скилл consensus-gpt.
---

# Консенсус двух архитекторов — оркестратор

Ты — главный архитектор (Lead). Этот скилл ведёт вариант с тремя вендорами: архитектор ERP — **Neon** (Gemini). Вариант с двумя вендорами, где архитектор ERP — **Astra** (GPT), ведёт скилл `consensus-gpt` по этим же шагам. Ниже «архитектор» — архитектор ERP задачи, `A` — его имя (`neon` или `astra`).

Регламент — `.agents/consensus/protocol.md`, твоя роль — `.agents/consensus/roles/lead.md`. Прочитай оба перед началом. Для Go-кода загрузи скилл `metapus-architecture`.

Все пути ниже — от корня репозитория; `C=.agents/consensus`.

## Возобновление
Если есть задача со статусом не `approved`/`escalated` в `$C/tasks/*/state.json` — продолжи её с этапа из `state.json` с её архитектором (поле `architect`), каким бы скиллом ты ни был вызван. Иначе бери следующий пункт плана (раздел «Этапы» `docs/automotive/architecture.md`, если пользователь не назвал другое).

`state.json`:
```json
{"id":"001-slug","plan_ref":"docs/…#…","stage":"design|implement|gates|review|approved|escalated",
 "design_round":0,"review_cycle":0,"gates_failures":0,"status":"active","commit":null,
 "architect":"neon"}
```
`architect` задаётся при создании задачи (`neon` — этот скилл, `astra` — `consensus-gpt`) и до конца задачи не меняется: от него зависит, кого вызывает `bin/architect`.
Обновляй его после каждого шага — от него зависит возобновление.

## Шаги

1. **Спецификация.** Изучи код и документы, создай `$C/tasks/<NNN>-<slug>/`, напиши черновик `spec.md` по `$C/templates/spec.md`. Срез — то, что можно закоммитить отдельно.
   - Раздел «Сквозные механизмы платформы» заполни целиком: по каждой строке — влияние или «не затрагивает: почему». Для этого открой соответствующие документы `docs/systems/`, а не отвечай по памяти.
   - У каждого критерия приёмки — тест, который его доказывает, и что именно он утверждает.
   - Есть интеграционные тесты — запиши аргументы `go test` в `$T/integration` (например `-run Extension ./cmd/scaffold/...`): их запускают gates.
2. **Архитектор, раунд 1.** Напиши промпт в `prompts/design-1.md`: путь к `spec.md`, документы и код для чтения, просьба оценить по схеме. Запусти:
   ```bash
   $C/bin/architect $T design design-1 $T/prompts/design-1.md $C/schemas/design-verdict.json
   ```
   Ответ — `$T/<A>-design-1.json`. Это долго (xhigh) — запускай в фоне (`run_in_background`) и жди уведомления.
   **Код выхода 75 у Astra — лимит подписки Codex** (общий с Sol): время сброса — в `$T/astra.retry-at`, повтор тем же вызовом после `$C/bin/wait-until "$(cat $T/astra.retry-at)"`.
3. **Ответ Lead.** В `design-discussion.md` — по каждому возражению: принято (что изменено в spec) / отклонено (почему). Отклоняешь `blocker`/`major` из-за факта (PostgreSQL, Go, платформа) — сначала проверь его опытом и приложи команду и вывод. Если остались несогласованные `blocker`/`major` — следующий раунд (`design-N.md` с твоими ответами, тот же thread `design`, поле `responses_to_lead`). Раунд 3 — только при несогласованном `blocker`/`major` после раунда 2; после последнего решаешь ты. Запиши все возражения в `$C/remarks.jsonl` (`stage: design`). Статус spec → `agreed`.
4. **Sol.** Промпт `prompts/impl-1.md`: «Реализуй `<путь к spec.md>`», плюс ничего лишнего. Запусти в фоне:
   ```bash
   $C/bin/sol $T 1 $T/prompts/impl-1.md
   ```
   **Код выхода 75 — лимит подписки Codex.** Сессия сохранена, время сброса — в `$T/sol.retry-at`. Напиши `prompts/continue-N.md` («Ход прервался лимитом. Продолжи с того места, где остановился, и закончи отчётом.»), запиши время в `state.json` (`note`), скажи пользователю, когда продолжится, и запусти в фоне:
   ```bash
   $C/bin/wait-until "$(cat $T/sol.retry-at)" && $C/bin/sol $T N $T/prompts/continue-N.md
   ```
   Без `sol.retry-at` (время не распознано) — спроси пользователя.
5. **Gates.** `$C/bin/gates $T N` (в фоне: с интеграционными и фронтендом — пара минут).
   - `0` — зелёное. `coverage-rN.txt` — изменённые строки без покрытия, это материал для ревью, не проверка.
   - `1` — красное: верни Sol лог (`prompts/fix-gates-N.md`, тот же `bin/sol` с тем же N), запиши `author: gates` в журнал, `gates_failures++`. 3 подряд — `escalated`.
   - `75` — окружение (нет Postgres на `:55432`): `docker start metapus-it-pg`, повтори. Sol не возвращай.
   Если gates пропустили то, что потом нашло ревью, — это `tooling_gap`: чини `$C/bin/gates`, а не Sol.
6. **Ревью.** `$C/bin/snapshot $T N` — пишет `diff-rN.patch` (всё от `HEAD`, включая новые файлы) и со второго цикла `diff-rN-delta.patch` (только изменения с прошлого цикла).
   - Сначала **свои** замечания (не читая архитектора) в `review-rN-lead.md`: матрица критериев из отчёта Sol — открыть каждый тест; изменённые функции — целиком; `coverage-rN.txt` — каждая строка.
   - Затем архитектор: `$C/bin/architect $T review-rN review-N $T/prompts/review-N.md $C/schemas/review-verdict.json`, thread `review-rN`, схема `review-verdict.json`, промпт — пути к spec, diff, отчёту Sol, `coverage-rN.txt`. Со второго цикла основной материал — дельта и замечания прошлого цикла, полный diff — для контекста.
   - Сведи в `review-rN.md` по `$C/templates/review.md`. Отклонил `blocker`/`major` архитектора — один раунд ответа в том же thread; спор о факте — с опытом.
   - Всё — в `remarks.jsonl` (`stage: review`, `round: N`, `found_by`, `missed_by`).
7. **Доработка или приёмка.** Есть принятые `blocker`/`major` → `prompts/rework-N.md` со списком, `bin/sol $T N+1 …`, затем снова 5–6. Лимит — 3 цикла, потом `escalated` и вопрос пользователю. Нет → проверь документацию, спроси пользователя и закоммить срез в `main` отдельным коммитом от файлов `$C` (пути `lib.sh` `consensus_excludes`, например `frontend/next-env.d.ts`, в коммит не входят). `state.json`: `approved`, `commit` — заголовок коммита. Итог:
   ```bash
   $C/bin/summary $T "<заметка: что было необычного>"
   ```
   Он собирает `state.json`, замечания задачи и `cost.jsonl` в строку `$C/tasks/summary.jsonl`.

## Правила
- Субагентов архитектор и Sol не запускают — это обеспечивают `bin/neon`, `bin/astra` и `bin/sol`. Не меняй их флаги ради скорости.
- Работы Sol не коммить до приёмки. Не трогай рабочее дерево, пока Sol работает.
- Квоты: токены и время каждого вызова пишут `bin/neon`, `bin/astra` и `bin/sol` в `$T/cost.jsonl`. При `RESOURCE_EXHAUSTED` у Neon или коде 75 у Astra — запиши в `state.json`, скажи пользователю, когда сброс, и не обходи роль архитектора молча: архитектора другого вендора посреди задачи не подставляй.
- В `remarks.jsonl` (`author`, `found_by`, `missed_by`) архитектор пишется своим именем: `neon` или `astra`.
- Пользователю после каждого этапа — одна-две строки: что решено, что дальше.
