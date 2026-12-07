# 019 — обсуждение проектирования

## Раунд 1 (Neon: agree_with_changes)

Факты Neon проверены по коду: `PostAndSave` вызывает `RunBeforeCreate` и для `GetVersion() > 1` (`header_document_service.go:471`); `ExpectedSchemaVersion = 9` (`internal/core/version/version.go:11`); `LOCK TABLE` в проекте не используется; `router.go` импортирует `v1/handlers`; у `dto.ImportRowError` нет кода. Все замечания приняты, спорить о фактах не пришлось.

| # | Важность | Решение |
|---|---|---|
| N1 | major | Принято. Модель, `Effective`, порт `Repository` и `Service` — в `internal/domain/options`; в `v1` — только объявление и `.Option()`; обработчик тонкий. |
| N2 | blocker | Принято. Хук `OnWithPriority(BeforeCreate, math.MinInt, …)`, проверка только при `GetVersion() <= 1`; критерий 5 проверяет `PostAndSave` существующего и то, что хук `Configure` не вызван при отказе. |
| N3 | major | Принято. Точный порядок `Set` (п. 7 spec): ключ → проверка зависимостей по действующему состоянию → «без изменений» с учётом устаревшей строки → запись → включение родителя пишет `false` детям, которые иначе ожили бы → событие на каждую записанную строку в той же транзакции. Отдельный модульный критерий 4. |
| N4 | major | Принято. `ImportRowError.code`; без `matchByCode` — мгновенный отказ до блокировки справочника; критерий 5 проверяет обновление существующей строки с `matchByCode`. |
| N5 | major | Принято. `ExpectedSchemaVersion = 10`, формат миграции, проверки пакетов `version` и `migration`; формулировка про «отдельный домен». |
| N6 | major | Принято. Рекомендательная блокировка нового класса с условием READ COMMITTED в том же запросе, `WithWriteLock`, `Set` вне блокировки — ошибка; критерий 7 с гонкой и отказом вне READ COMMITTED. |
| N7 | major | Принято. Массивы не `null`; `Details` — прямые соседи в порядке объявления; порядок middleware права → step-up; контракты в `contracts/system.go` и `TestPlatformServiceRoutesHaveWireContracts`; недостающие файлы в таблице. |
| N8 | major | Принято. Обвязка `cmd/scaffold` описана в критерии 6; изоляция тенантов, `repost`, основание из выключенной в включённую, проброс через обёртку `*AutoDocument`; репозиторий — файл `options_repo.go` в `postgres`. |
| N9 | minor | Принято: строка «Глобальный поиск» в таблице, фильтрация — в срезе 020. |
| N10 | minor | Принято: `OptionDescription` и `OptionCanDisable` — в «Что не входит» и в документации, вместе с `workshop_stock`/`tire_storage`. |
| N11 | minor | Принято: `CreateBasedOnDef.Option`, проверка опции цели до `readBasis`. |
| N12 | minor | Принято: длина ключа ≤ 64, пробельная подпись, `nil`-настройки, дубли зависимостей, нулевой дескриптор, `Option(nil)`, `.Option()` после регистрации, закрытие вместе с `ResolvePoints`, копия зависимостей. |
| N13 | nit | Принято: `pkg/sdk/apperror` явно, `TestCompatible`, «Пока не сделано» — добавление, а не удаление. |

Несогласованных `blocker`/`major` нет — раунд 2 не нужен. Статус spec → `agreed`.
