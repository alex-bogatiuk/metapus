## Сделано

- В реестр платформы добавлены точки замены с проверкой слоя, дескриптора и порядка регистрации. Реестр собирает реализации при запуске. Публичный фасад доступен в SDK 5.4.0. [Реестр точек](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/infrastructure/http/v1/points.go) · [SDK registry](/Users/alexandrbogatiuk/GolandProjects/metapus/pkg/sdk/registry/registry.go)
- `trade` подключает `LinePrices` к записи заказа покупателя. Базовый порт читает регистр цен, а `FillPrices` проверяет ответ, заполняет строки с нулевой ценой и рассчитывает суммы с округлением половин от нуля и проверкой переполнения. [Точка LinePrices](/Users/alexandrbogatiuk/GolandProjects/metapus/configurations/trade/content/points.go) · [Порт расчёта](/Users/alexandrbogatiuk/GolandProjects/metapus/configurations/trade/domain/pricing/pricing.go) · [FillPrices](/Users/alexandrbogatiuk/GolandProjects/metapus/configurations/trade/domain/documents/customer_order/state.go:116)
- Подняты `trade.Version` и `automotive.BaseVersion` до `5.0.0`. Обновлены контракт точки, план «Автобизнеса», README `trade` и документация SDK. [Контракт точки](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/systems/configuration-layers.md) · [CHANGELOG SDK](/Users/alexandrbogatiuk/GolandProjects/metapus/docs/sdk/CHANGELOG.md)

## Критерии приёмки

| # | Тест (пакет · имя) | Ключевая проверка |
|---|---|---|
| 1 | `./internal/infrastructure/http/v1` · `TestReplacementPointWrapsTheBase` | Без замены `Get` возвращает исходную реализацию. С заменой возвращает результат обёртки, получившей тот же экземпляр базы как `next`. Повторный `ResolvePoints` обёртку не вызывает. |
| 2 | `./internal/infrastructure/http/v1` · `TestReplacementPointRejectsMisuse` | Проверены паники для запрещённых и нулевого слоёв, дубликатов, необъявленной точки, другого дескриптора с тем же ключом и нарушений порядка. Проверены `nil` аргументы, типизированные `nil` базы и результата, неинтерфейсный тип и четыре недопустимых ключа. Паники содержат ключ, а при `nil`-дескрипторе — `<nil>`. |
| 3 | `./internal/infrastructure/http/v1` · `TestReplacementPointWrapsTheBase` | Один дескриптор привязан к двум реестрам. Замена во втором реестре не меняет реализацию первого. |
| 4 | `./internal/configuration` · `TestStackResolvesReplacementPoints` | После `Compose` база возвращает исходный ответ, стек — ответ обёртки. Возврат `nil` из обёртки вызывает панику с ключом при сборке стека и при сборке HTTP-контрактов. |
| 5 | `./configurations/trade/content` · `TestOrderLinesTakeThePriceList` | Проверены цена на дату заказа, более поздняя установка, другой и отсутствующий вид цен, перепроведение и отмена установки. Две строки одной номенклатуры получают цены, ручная цена сохраняется. Цены в другой валюте и строки без записи в регистре пропускаются. Запрос с уже оценёнными строками возвращает пустой ответ даже без контекста тенанта. |
| 6 | `./configurations/trade/domain/documents/customer_order` · `TestFillPricesAsksThePricer` | Порт получает все поля шапки и строки, включая ручную цену. Проверены заданные и `nil` вид цен и плательщик, выдача `LineID` до вызова, разные цены и суммы по двум `LineID` одной номенклатуры, сохранение ручной строки, пропуск вызова для уже оценённого заказа и возврат ошибки порта. |
| 7 | `./configurations/trade/domain/documents/customer_order` · `TestFillPricesAsksThePricer/unknown_line`, `/already_priced_line`, `/negative_price`, `/zero_price`, `/amount_overflow` | Чужой ключ, ключ оценённой строки, отрицательная цена и переполнение дают внутреннюю ошибку с ключом точки и `LineID` без значений цен. При нулевом ответе строка сохраняет исходные цену и сумму. |
| 8 | `./configurations/trade/domain/pricing` · `TestLineAmount` | `0,5 × 101 → 51`, `1,5 × 101 → 152`, `−0,5 × 101 → −51`, `0,4 × 101 → 40`. Проверены целое и нулевое количество, точные границы `int64` и ошибка переполнения в обе стороны без сумм. |
| 9 | `./configurations/trade/content` · `TestLinePricePointReplacedByAddOn` | В стеке проверены `POST` черновика и с проведением, `PUT` черновика и `PUT /repost`. Для A цена регистра удваивается, B получает фиксированную цену. Новые строки оцениваются, ранее оценённые и ручная строка сохраняют цены и суммы. Чужой `LineID` даёт общий 500, заказ отсутствует в БД. Оба варианта `POST` на одной базе дают цену регистра для A и ноль для B. |
| 10 | `./configurations/automotive/content` · `TestAnAutomotiveTenantHoldsItsBase`, `TestAutomotiveKeepsTheConfigurationContract`<br>`./configurations/trade/content` · `TestTradeKeepsTheConfigurationContract` | Сборка принимает `automotive` с `BaseVersion 5.0.0` поверх `trade 5.0.0`. Тесты сверяют заявленные версии SDK и проверяют схему и работу базового документа в тенанте надстройки. |

## Проверки

- `go build ./... && go vet ./... && go vet -tags integration ./...` — прошла.
- `go test -short ./internal/architecture/...` — прошла.
- `go test -short -race ./internal/infrastructure/http/v1/ ./internal/configuration/ ./configurations/trade/... ./configurations/automotive/... ./pkg/sdk/...` — прошла.
- `golangci-lint run ./internal/infrastructure/http/v1/... ./internal/configuration/... ./configurations/... ./pkg/sdk/...` — 0 замечаний.
- `go run ./cmd/http-contracts -check` — контракты всех четырёх конфигураций совпали.
- `make check-configurations` — сборка Go, проверка типов и сборка фронтенда прошли для всех четырёх конфигураций.
- `go test -tags integration -p=1 -count=1 -v` с обеими строками файла `integration` — все четыре теста прошли на PostgreSQL.
- `git diff --check` — прошла.

## Отступления

- Добавил разрешение точек в сборку HTTP-контрактов. Генератор собирает реестр отдельно от `Compose`, поэтому вызов нужен и там, чтобы ошибка обёртки обнаруживалась при генерации. [Сборка HTTP-контрактов](/Users/alexandrbogatiuk/GolandProjects/metapus/internal/configuration/http_contracts.go:36)
- В вызове `DeclarePoint[pricing.LinePricer]` тип интерфейса указан явно. Go не выводит один параметр типа одновременно из дескриптора интерфейса и аргумента конкретного типа. Сигнатура API соответствует спецификации.

## Вопросы к архитекторам

- Нет.