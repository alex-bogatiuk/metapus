## Сделано

| Замечание | Изменение | Тест |
|---|---|---|
| N1 (major) | `RegisterPrices` возвращает `apperror.NewInternal` с причиной в цепочке `%w`. Платформа журналирует причину. Контракт `LinePricer` описывает общий ответ и ограничение на содержание ошибки. | `./configurations/trade/content` · `TestOrderLinesTakeThePriceList/canceled_register_read_keeps_the_cause` |
| N2 (minor) | `ResolvePoints` перенесена из методов `FactoryRegistry` в пакетную функцию `v1`. Её вызывают `Compose`, сборка собственных HTTP-контрактов и `NewRouter`. | `./pkg/sdk/registry` · `TestRegistryDoesNotExposePointResolution` |
| N3 (minor) | Реестр закрывает регистрацию и вызывает обёртки по отсортированным ключам. `Get` становится доступен для всех точек после успешной сборки. Повторный вызов после успеха пропускает сборку, после паники сообщает о незавершённом разрешении. | `./internal/infrastructure/http/v1` · `TestReplacementPointGetWaitsForAllWrappers`, `TestReplacementPointResolutionUsesSortedKeys`, `TestReplacementPointRejectsMisuse`, `TestReplacementPointWrapsTheBase` |
| N4 (minor) | `FillPrices` отклоняет повторный `LineID` до изменения строк и вызова порта. Идентификаторы для Go-строк без `LineID` записываются после проверки уникальности. | `./configurations/trade/domain/documents/customer_order` · `TestFillPricesAsksThePricer/duplicate_line_ID` |
| N5.1 (minor) | Ответы порта с ошибочной записью и корректной ценой другой строки проверяются вместе. | `./configurations/trade/domain/documents/customer_order` · `TestFillPricesAsksThePricer/{unknown_line,already_priced_line,negative_price,amount_overflow}` |
| N5.2 | Проверены объявление и замена с нулевым дескриптором. | `./internal/infrastructure/http/v1` · `TestReplacementPointRejectsMisuse/zero_descriptor` |
| N5.3 | Роутер проверен с реестром, собранным напрямую через `RegisterInLayer`. | `./internal/infrastructure/http/v1` · `TestNewRouterResolvesReplacementPoints` |
| N5.4 | Проверены запуск с регистрацией из `Server.Register` и сборка HTTP-контрактов одной базы. | `./internal/configuration` · `TestStackResolvesReplacementPoints` |

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/infrastructure/http/v1` · `TestReplacementPointWrapsTheBase` | `Get` возвращает реализацию базы без замены и результат обёртки при замене. Обёртка получает исходный экземпляр через `next` и вызывается ровно один раз, включая повторное разрешение. |
| 2 | `./internal/infrastructure/http/v1` · `TestReplacementPointRejectsMisuse`, `TestReplacementPointGetWaitsForAllWrappers`, `TestReplacementPointResolutionUsesSortedKeys`<br>`./pkg/sdk/registry` · `TestRegistryDoesNotExposePointResolution` | Проверяются паники для запрещённых и нулевого слоёв, дубликатов, необъявленной точки, другого дескриптора с тем же ключом, запрещённого порядка вызовов, недопустимых ключей и типа, `nil` аргументов и типизированных `nil` реализации и результата. Для нулевого дескриптора требуется `NewPoint`. Попытки регистрации внутри обёртки отклоняются. Чтение точки до завершения разрешения паникует в обоих порядках. После паники обе точки недоступны, а повторное разрешение паникует. При двух ошибочных обёртках первым во всех запусках указан меньший ключ. Метод разрешения отсутствует в SDK. |
| 3 | `./internal/infrastructure/http/v1` · `TestReplacementPointWrapsTheBase` | Один дескриптор используется в двух реестрах. Замена во втором не влияет на первый. |
| 4 | `./internal/configuration` · `TestStackResolvesReplacementPoints`<br>`./internal/infrastructure/http/v1` · `TestNewRouterResolvesReplacementPoints` | `Compose` разрешает точку базы и стека. Серверный путь с `WithRegister` применяет реализацию из `Server.Register`. `OwnHTTPContractBundles(base)` разрешает реализацию базы. Ошибочная обёртка вызывает панику с ключом при сборке стека и его контрактов. `NewRouter` разрешает точку реестра, собранного без `Compose`. |
| 5 | `./configurations/trade/content` · `TestOrderLinesTakeThePriceList` | Проверены дата, более поздняя установка, выбор и отсутствие вида цен, перепроведение и отмена проведения установки, сохранение ручной цены, две строки одной номенклатуры, другая валюта и отсутствие записи в регистре. Полностью оценённый запрос возвращает пустой ответ даже без контекста тенанта. Отмена запроса с заданным видом цен и неоценённой строкой даёт `context.Canceled` через `errors.Is` и код `INTERNAL_ERROR`. |
| 6 | `./configurations/trade/domain/documents/customer_order` · `TestFillPricesAsksThePricer` | Порт получает полную шапку с заданными и `nil` видом цен и плательщиком, все строки и назначенный до вызова `LineID`. Две строки одной номенклатуры получают разные цены и суммы по `LineID`. Ручная строка сохраняется, для полностью оценённого заказа порт пропускается, ошибка порта возвращается. Дубликат `LineID` даёт внутреннюю ошибку с ключом и идентификатором до вызова порта. Все строки, включая строку с незаполненным `LineID`, остаются прежними. |
| 7 | `./configurations/trade/domain/documents/customer_order` · `TestFillPricesAsksThePricer/{unknown_line,already_priced_line,negative_price,zero_price,amount_overflow}` | Чужой ключ, ключ оценённой строки, отрицательная цена и переполнение дают внутреннюю ошибку с ключом точки и `LineID` без значений цен. При каждом ошибочном ответе ни одна строка не меняется, даже когда ответ содержит корректную цену другой строки. При нулевой цене первая строка сохраняет цену и сумму, корректный ответ для второй применяется. |
| 8 | `./configurations/trade/domain/pricing` · `TestLineAmount` | Проверены 0,5 × 101 = 51, 1,5 × 101 = 152, −0,5 × 101 = −51, 0,4 × 101 = 40, целое и нулевое количество, границы `int64` и ошибка переполнения в обе стороны без сумм. |
| 9 | `./configurations/trade/content` · `TestLinePricePointReplacedByAddOn` | Для стека проверены создание черновика и запись с проведением, обновление и перепроведение с новыми строками. A получает удвоенную цену регистра, B — фиксированную. Существующие цены и суммы сохраняются. Чужой `LineID` даёт общий 500 и заказ отсутствует в БД. Оба варианта `POST` на одной базе дают цену регистра для A и ноль для B. |
| 10 | `./configurations/automotive/content` · `TestAnAutomotiveTenantHoldsItsBase`, `TestAutomotiveKeepsTheConfigurationContract`<br>`./configurations/trade/content` · `TestTradeKeepsTheConfigurationContract` | Стек принимает `automotive.BaseVersion 5.0.0` с `trade 5.0.0`. Проверены версии SDK, схема и работа документа базы в тенанте надстройки. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошла.
- `go test -short ./internal/architecture/...` — прошла.
- `go test -short -race ./internal/infrastructure/http/v1/ ./internal/configuration/ ./configurations/trade/... ./configurations/automotive/... ./pkg/sdk/...` — прошла.
- `golangci-lint run ./internal/infrastructure/http/v1/... ./internal/configuration/... ./configurations/... ./pkg/sdk/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — контракты всех четырёх конфигураций совпали.
- `go test -tags integration -p=1 -count=1 -v` с обеими строками файла `integration` и `METAPUS_TEST_ADMIN_DSN` — четыре теста прошли на PostgreSQL.
- Проверка тестов N5.1 через `go test -overlay` — все четыре ошибочных подтеста выявили преждевременную запись корректной цены. Подмена использовалась только в этом прогоне.
- `make check-configurations` — Go, TypeScript, сборка фронтенда и HTTP-контракты проверены для `none`, `crypto`, `trade` и `automotive`.
- `git diff --check` — прошла.

## Отступления

- По принятому N2 сборка использует пакетную функцию `v1.ResolvePoints(reg)`. Исходная спецификация описывает метод реестра.
- Политика файловой системы отклонила запись по запрошенному пути `.agents/consensus/tasks/018-line-price-point/sol-r2.md`. Отчёт сохранён в `/tmp/metapus-018-r2.MkWaj0/sol-r2.md`.

## Вопросы к архитекторам

- Нет.
