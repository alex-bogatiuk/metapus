# 007 — ревью Lead, цикл 1 (до чтения Astra)

Прочитано: `rate_feed/worker.go` (`doFetch`, `fetchWithPool`), `coingecko.go` (дельта), отчёт `sol-r1.md`, матрица критериев. Gates r1 зелёные: build, vet, arch, lint, unit, contracts, integration (35 PASS, FAIL и SKIP нет), typecheck, lint-fe, unit-fe. Браузерный прогон критерия 12: 13 из 13 по отчёту Sol, в Linux-контейнере.

## Матрица
Критерии 1–13 сопоставлены тестам, как в отчёте Sol.

## Отступления Sol
- Строки скилла `metapus-architecture` (`SKILL.md:98`, `references/boundaries.md:92`) Sol трогать не мог, их исправил Lead. Новые формулировки: демо-источники — `SeedEnv.RateSources`, соответствия — `demoseed.MapRate`, ключ CoinGecko — только в пуле.
- `.env.crypto.local:64` — локальный, игнорируемый git файл владельца. Сообщить пользователю.
- `isFolder` убран из фикстуры токена — правка тестовых данных под строгий контракт. Принимаю.

## Покрытие
Строки 89–92 `doFetch` — ветка ошибки `Finish` с записью `Fail`. Она была и раньше, срез её только перенёс.

## Замечания
Нет. Наблюдение: `fetchBatch` возвращает `PoolUnavailableError.Unwrap()`, то есть общее «Нет доступных аккаунтов интеграции» — без внутренних подробностей (CWE-209 соблюдён).
