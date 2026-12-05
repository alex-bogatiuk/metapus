# 008 — обсуждение спецификации

## Раунд 1 (Astra: agree_with_changes)

Все факты проверены чтением кода: `list_export.go:53` и `document.go:843` вызывают `json.UnmarshalPreserveNumbers`; `merchant-v1.yaml:383,388` требует `logIndex`; `report-variants.ts:15` объявляет `scale`.

| # | Важность | Решение Lead |
|---|---|---|
| N1 | blocker | принято: строгий разбор вложенного `filter` в выгрузке и массовом действии; критерий 3 переписан на оба входа, 400 до сервиса, точное значение без `scale`; GET `?filter=` — в «Что не входит» с явной фиксацией поведения |
| N2 | blocker | принято: `merchant-v1.yaml` в срезе, `info.version` поднимается, тест договора схемы и маппера; `configuration.Versioned` и `MerchantWebhookAPIVersion` не трогаются — обоснование в п. 6 |
| N3 | major | принято: `eventKind` в Go и TS `Payment`, три идентичности в документации, TS проверяется компилятором; Python — словарь, без изменений |
| N4 | major | принято: `scale` из Zod-схемы вариантов; проверка восстановления варианта; пропуск варианта в автоматизациях — отдельная задача («Что не входит») |
| N5 | major | принято: тест через фабрику на typed-nil `Service` и `FeeBudgetManager` |
| N6 | minor | принято: критерии 1–2 дополнены ревью diff |
| N7 | minor | принято: формулировка комментария `GetTenantID` |

Несогласованных blocker/major нет. Статус spec — agreed.
