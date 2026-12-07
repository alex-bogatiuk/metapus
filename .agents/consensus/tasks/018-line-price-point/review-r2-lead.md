# Ревью Lead, цикл 2 (до чтения Neon)

Прочитаны целиком: `v1.ResolvePoints`, `buildImplementation`, `markResolved`, `FillPrices`, `RegisterPrices.LinePrices`, `pkg/sdk/registry/registry_test.go`; тесты по матрице `sol-r2.md`.

- N1: причина в цепочке `%w`, лога в конфигурации нет, doc-комментарий `LinePricer` обновлён; тест с отменённым контекстом через `errors.Is`. Закрыто.
- N2: пакетная функция; `TestRegistryDoesNotExposePointResolution` проверяет отсутствие метода в наборе методов алиаса. Закрыто.
- N3: регистрация закрывается до обёрток, обход по `slices.Sorted`, `resolved` — вторым проходом после всех обёрток; повтор после паники — `points: resolution did not complete`. Закрыто.
- N4: проверка дубля до записи `LineID` в строки и до вызова порта; сгенерированные ID пишутся в строки после проверки уникальности. Закрыто.
- N5: ошибочные подтесты с корректной записью второй строки (Sol подтвердил опытом через overlay, что преждевременная запись ловится), нулевой дескриптор, `NewRouter` без `Compose`, путь `WithRegister` и `OwnHTTPContractBundles(base)`. Закрыто.

Новых замечаний нет. `v1.ResolvePoints(nil)` паникует разыменованием, но все вызовы проверяют реестр раньше (`NewRouter`) или строят его сами (`Compose`, `OwnHTTPContractBundles`) — приемлемо.
