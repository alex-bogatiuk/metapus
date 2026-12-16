# 031 — обсуждение проектирования

## Раунд 1 (Astra, `astra-design-1.json`): agree_with_changes

| # | Важность | Тема | Решение Lead |
|---|---|---|---|
| N1 | blocker | Уникальность JSON-имён движения | **Принято.** `NewSchema` проверяет уникальность JSON-имён между измерениями и ресурсами, против полей `MovementBase` и зарезервированного `recorder` (имя и колонка). Критерий 1 — отдельные подтесты-отказы. |
| N2 | major | Несовместимое изменение SDK | **Принято.** `accumulation.Field`/`New` реэкспортированы (`pkg/sdk/registers/accumulation/accumulation.go`); по `docs/sdk/README.md` («до первого production-релиза удаление API входит сразу в мажорную версию») — 7.0.0, все конфигурации, CHANGELOG. Критерий 12. |
| N3 | major | Фикстуры регистров без `json` | **Принято, подтверждено опытом:** `cmd/scaffold/addon_movements_integration_test.go` объявляет движения `ItemID string \`db:"item_id" register:"dimension"\`` без `json`. Все фикстуры получают теги, отрицательные сохраняют свою причину; `integration` — пакеты целиком с `cmd/scaffold`. Критерий 13. |
| N4 | major | Регистратор и словарь CEL в редакторе | **Принято с уточнением.** Вместо подсказок из `/meta` — серверный словарь `GET /security/rules/fields/:entity` (`DocFields` + образец `doc` тем же построителем). Логический `recorder` остаётся в `/meta` для отчётов и FLS; в CEL — `recorderId`/`recorderType`. Критерии 8, 9. |
| N5 | major | Тесты не отличают отказ от ошибки CEL | **Принято.** Критерии 4–7: точные наборы строк, разрешённая строка видна, вычисление и отказ отдельно, `valid` в `validate`, `POST`/`PUT` с fake-репозиторием. |
| N6 | minor | HTTP-контракт `/meta` регистра | **Принято.** Критерий 3 (`TestRegisterMetadataContract`), критерий 11 — `TestTradeRegisterReports`. |

Несогласованных `blocker`/`major` нет — второй раунд не нужен.

## Решение
Спецификация `agreed` после раунда 1: JSON-имена полей регистра в `/meta` и CEL, проверка имён в `NewSchema`, серверный словарь полей правила, SDK 7.0.0.
