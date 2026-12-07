# 016 — ревью, цикл 2

Gates: зелёные (`gates-r2.log`; первый прогон упал из-за очистки кеша сборки Go во время прогона — окружение, лог в `logs/gates-r2-cache-wiped.log`) · Интеграционные: зелёные (`integration-r2.log`) · Покрытие: `coverage-r2.txt` · Diff: `diff-r2.patch` (дельта: `diff-r2-delta.patch`) · Ревью Lead: `review-r2-lead.md` · Neon: `neon-review-2.json` (approve)

## Матрица критериев
| # | Тест | Доказывает? |
|---|---|---|
| 1 | `TestTwoExtensionsOfOnePlatformCatalog` | да для справочника (путь документа — N3 цикла 1, wontfix) |
| 2–5, 7–9 | без изменений с цикла 1 | да |
| 6 | `TestContractPriceTypeLocksCurrency/currency_update_waits_for_contract_commit` | да: остановка `BEFORE INSERT ON cat_contracts` после `BeforeWrite` и до вставки строки расширения; без `FOR SHARE` падает (опыт Sol через `-overlay`) |
| 10–11 | gates, `route-extensions.spec.ts` | да |

## Замечания

| # | Нашли | Важность | Причина | Файл | Замечание | Решение Lead |
|---|---|---|---|---|---|---|
| L5 | lead | nit | executor_error | `contract_price_type_integration_test.go:367` | проверка отсутствия строки расширения в триггере всегда истинна (FK на заголовок) | wontfix: не мешает, окно доказывает точка `BEFORE INSERT` |

Neon: замечаний нет; N2 закрыт, правки Lead по N1, N4, N5 и L3 точны. Непокрытые строки — ветки ошибок БД и wontfix N3.

## Итог
На доработку: — · Записано без доработки: L5 · Статус: approved (ожидает коммита)
