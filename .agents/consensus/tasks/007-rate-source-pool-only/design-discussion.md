# 007 — обсуждение спецификации

## Раунд 1 (Astra, `astra-design-1.json`, вердикт agree_with_changes)

Все возражения приняты. Факты N1, N4, N5 Lead проверил чтением кода:
- `UpdateRateSourceRequest.ApplyTo` присваивает пул только при `!= nil`, а `StringPtrToIDPtr` превращает и пропуск, и `null` в `nil`;
- `jsoncodec` ставит `binding.EnableDecoderDisallowUnknownFields = true`;
- в `configs/.env.example:88` лежит непустой ключ, в `single-tenant-deployment/.env.example:79` — пустой, потребителя в Go нет.

| # | Важность | Решение |
|---|---|---|
| N1 | major | принято: `OptionalID` в обновлении, п. 2, кр. 2(в), 6 |
| N2 | major | принято: `PoolUnavailableError.RetryAt` → `FetchResult.RetryAt`, п. 4, кр. 4 |
| N3 | major | принято: настоящий профиль и записывающий `Base` RoundTripper, кр. 2–3 |
| N4 | major | принято: п. 11; владельцу — рекомендация отозвать ключ |
| N5 | major | принято: 400 на маршрутах, кр. 6 |
| N6 | major | принято: `token-currency.spec.ts`, явный Playwright-прогон, кр. 12 |
| N7 | major | принято: сверка всех сопоставлений с целями RPC, без знания `rateSource:`, кр. 9 |
| N8 | minor | принято: подсказка стража, состав «Удалено», границы поиска, кр. 10 |
| N9 | major | принято: состояния выбора источника, текст настроек, последовательность настройки в документах, кр. 2 |
| N10 | minor | принято: кр. 7, строки XLSX, отчётов и прав в таблице влияния |

Несогласованных blocker и major нет. Спецификация согласована после раунда 1.
