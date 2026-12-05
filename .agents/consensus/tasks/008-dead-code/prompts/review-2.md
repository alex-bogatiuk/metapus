# Задача 008, ревью, цикл 2

Сводка цикла 1 — `.agents/consensus/tasks/008-dead-code/review-r1.md` (твои N1–N4, L1 Lead). N1 (очистка баз в gates) исправил Lead: `cmd/integration-test` печатает имена своих баз, `bin/gates` удаляет только их после зелёной строки. Остальное — Sol (`sol-r2.md`, материал для проверки).

Материал: дельта `.agents/consensus/tasks/008-dead-code/diff-r2-delta.patch` (основной), полный `diff-r2.patch`, `gates-r2.log`, `integration-r2.log`, `coverage-r2.txt`, `review-r2-lead.md`, `.agents/consensus/bin/gates`.

Что проверить:
1. Закрыты ли N1–N4 и L1 и доказывают ли это тесты.
2. Новый тег `contract:"nullable"` в `internal/infrastructure/http/contracts/generator.go`: нужен ли он, согласован ли с правилами присутствия полей генератора и с их документацией; не проще ли запретить `null` и оставить только отсутствие поля.
3. Разбор тела целиком через `DecodeRequestPreserveNumbers` в выгрузке и массовом действии: не потеряна ли прежняя обработка ошибок (`apperror` и коды ответа), проверка `binding`, лимиты.
4. `coverage-r2.txt`: `document.go:843-844` не покрыты — доказывает ли `TestFilterBodiesRejectUnknownItemKeys` отказ массового действия.

Отвечай по схеме `review-verdict.json`. Замечания нумеруй N1, N2, …
