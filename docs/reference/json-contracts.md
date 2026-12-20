# JSON-контракты

> **TL;DR:** Прикладной код использует только `internal/core/json`. Обычные
> HTTP/JSONB данные работают на строгих семантиках `encoding/json/v2`; v1
> изолирован только внутри явно названных, уже версионированных byte-протоколов.

> **Тип:** Reference
> **Аудитория:** Developer
> **Связанные:** [development-rules.md](development-rules.md), [request-lifecycle.md](../guide/04-request-lifecycle.md), [infrastructure-layer.md](../systems/infrastructure-layer.md)

---

## 1. Единая точка входа

Прямой импорт `encoding/json` в прикладном коде запрещён архитектурным тестом.
Основной facade — `internal/core/json`; Vault-плагины являются отдельными Go
modules и имеют локальный facade в `internal/json`.

Дефолт Metapus:

- case-sensitive имена полей;
- duplicate object names и невалидный UTF-8 отклоняются;
- nil slice/map сериализуются как `[]`/`{}`;
- HTML/JavaScript escaping выключен.

Фасад применяет настройки v2 без глобальных исключений v1.
За пропуск нулевого Go-значения у `bool` и числовых полей отвечает `omitzero`.
Сериализация и чтение `time.Duration` возвращают ошибку. Длительность
передаётся числом с единицей в имени поля, например `retryDelaySeconds`
в HTTP DTO. В структурах с JSON-тегами поле с `time.Duration` исключается
из JSON тегом `json:"-"`.

## 2. Профили

| Контур | API/адаптер | Семантика |
|---|---|---|
| Обычный marshal/unmarshal | `json.Marshal`, `json.Unmarshal` | product v2 defaults |
| Закрытый HTTP request | Gin `jsoncodec` / `json.UnmarshalStrict` | v2 + reject unknown + ровно одно значение |
| Dynamic `any` | `json.UnmarshalPreserveNumbers` / `Decoder.UseNumber` | number literals не становятся `float64` |
| PostgreSQL JSON/JSONB | `postgres.ConfigurePool`, `postgres.OpenPool` | те же product v2 defaults |
| Unsigned fingerprint schema v1 | `json.Canonicalize` | RFC 8785 с сохранением литералов целых; дубликаты имён и битый UTF-8 отклоняются |
| iTRX HMAC body | `json.MarshalLegacyV1NoHTMLEscape` | байты `encoding/json` v1 с `SetEscapeHTML(false)` для действующего контракта с поставщиком |
| Vault signing plugins | module-local `internal/json` | `DefaultOptionsV1()`; fingerprint — тот же `Canonicalize`, что в Metapus |

`Unmarshal` намеренно не отклоняет unknown fields вне HTTP: JSONB и ответы
внешних провайдеров должны допускать additive schema evolution. Закрытый
request DTO, напротив, fail-fast отклоняет опечатки и неверный регистр.

## 3. Byte-stable протоколы

`Deterministic(true)` сам по себе не является межверсионным wire-стандартом:
Go гарантирует стабильность для одного и того же binary, но не для разных
build/toolchain. Для хешей и подписей используйте `json.Canonicalize`:
RFC 8785 над уже сериализованным значением, литералы целых сохраняются,
дубликаты имён, битый UTF-8 и хвост после значения отклоняются.

Fingerprint и HMAC bytes заморожены golden-тестами; HMAC поставщика назван
`LegacyV1`. Новый подписываемый формат обязан:

1. получить новый `schema_version`;
2. определить канонизацию в спецификации (предпочтительно RFC 8785/JCS);
3. передавать финансовые целые значения строками, если они могут превышать
   безопасный IEEE-754 диапазон;
4. иметь golden vectors, проверяемые всеми производителями и потребителями;
5. не менять алгоритм существующей версии in-place. До первого production-релиза
   алгоритм версии можно заменить сразу, синхронно у всех производителей и
   потребителей и с новыми golden vectors (так fingerprint schema 1 перешёл с
   v1-канонизации на `Canonicalize`).

## 4. PostgreSQL pools

Любой новый product-код создаёт raw `*pgxpool.Pool` через
`postgres.OpenPool`. Если требуется собственный `pgxpool.Config`, после всех
локальных `AfterConnect` hooks вызывается `postgres.ConfigurePool`; helper
композирует hooks и устанавливает JSON/JSONB codecs на каждое соединение.

Прямой `pgxpool.New` допустим только в изолированном integration test, который
не проверяет product JSON serialization.


## Денежные HTTP-контракты

ERP-суммы (`unitPrice`, `amount`, `vatAmount`, `totalAmount`, `totalVat`) передаются как канонические строки целых minor units. Пример: `"9007199254740993"`. JSON number, дроби, экспоненты, пробелы, ведущие нули, `-0` и значения вне int64 отклоняются. Названия полей сохраняются. Go DTO использует `httpvalue.MinorUnits`; generic HTTP-проекции используют scoped codec из `http/jsoncodec`. `core/json` и domain `types.MinorUnits` сохраняют числовой codec для хранения и подписываемых протоколов.

Frontend использует проверяемый `MinorUnits` из `lib/money.ts`; ввод major units преобразуется без `Number`/`parseFloat` и без неявного округления. Вычисленный НДС округляется по действующему backend-правилу (half away from zero). Этот контракт применяется к ERP money-полям и общим экспортам; текущие криптодокументы используют отдельный `RawAmount`-контракт.

Денежная колонка отчёта объявляет `money: {currencyId, currencyCode, decimalPlaces}` — имена полей строки с валютной единицей. Эти проекции обязательны и проходят FLS/RLS/CEL. Значение колонки — строковые minor units; при недоступной валюте оно отсутствует/null. Итоги по денежной колонке — массив `{amount, currencyId, currencyCode, decimalPlaces}`, отдельно для каждой валюты; итог нескольких валют без конвертации не создаётся. Сумма нескольких int64 может превышать диапазон одной записи и остаётся точной целой строкой. XLSX сохраняет более 15 значащих десятичных цифр как текст, иначе использует числовую ячейку с форматом масштаба валюты.

Экспорт табличной части передаёт денежные ячейки строками minor units и объявляет для колонки `type: "money"`, `decimalPlaces: 0..18`. Количество уже в major units и повторно не масштабируется. Отдельный `npm run test:unit` проверяет точные числовые преобразования без браузера; входит в CI.

## Генерируемые wire-типы и проверки во время выполнения

`internal/infrastructure/http/contracts.Registry()` явно регистрирует request/response DTO и дополнительные проекции отчётов, поиска и ссылок. `go run ./cmd/http-contracts` обновляет два набора файлов, а `-check` проверяет их актуальность в CI и Makefile:

- платформенные `frontend/types/generated/http-contracts.ts`, `frontend/lib/generated/http-contract-schemas.ts` и `frontend/lib/generated/http-contract-routes.ts`. В них только контракты платформы и клиентских расширений. Платформенный слой генерируется отдельно, поэтому платформенный маршрут не может ссылаться на тип конфигурации;
- такие же три файла каждой конфигурации в `frontend/configuration/<имя>/types/generated/` и `lib/generated/`. Типы платформы они импортируют (`Platform.…`), а не объявляют заново. Конфигурация регистрирует свою таблицу маршрутов через `registerHTTPRoutes` из `lib/http-contracts` до первого запроса.

Новый DTO добавляется в реестр вместе с подключением схемы к API consumer. Coverage-тест обнаруживает пропущенные экспортируемые JSON DTO.

Генератор использует действующий `http/jsoncodec`, чтобы определить присутствие и nullable-представление полей. В JSON v2 `omitempty` не убирает false и numeric zero; `omitzero` убирает нулевое Go-значение. Указатель в response с `omitempty` — опциональное поле без null, указатель без omission — nullable. Для input учитывается `binding:"required"`. Необязательный входной срез, который принимает и отсутствие поля, и `null`, помечается тегом `contract:"nullable"`: генератор добавляет `null` в TS-тип и Zod-схему (`filter?: FilterItemInput[] | null` у `Filter []filter.Item` выгрузки и массового действия по фильтру). Тег действует только на срезы input; у поля с `binding:"required"` он не делает тип nullable. Required денежное поле принимает строку `"0"`, но не null или JSON number. Неизвестные custom codecs и JSON options требуют явного transport mapping и останавливают генерацию.

Zod-схемы проверяют wire-структуру и денежный codec, а не заменяют прикладную валидацию и авторизацию. Request-объекты закрыты; намеренно динамические attributes/raw JSON имеют JsonValue/JsonObject. Enum в форме может быть уже строкового поля Go DTO: masked FLS response не должен превращаться в выдуманный default. Выбранное значение проверяется при построении изменения. Ручные схемы с дополнительными правилами связываются с generated DTO через satisfies.

Клиенты справочников используют `createCatalogApi`, а операции документов определяются метаданными. Report grouping и export используют сохранённый запрос сформированного результата: несформированные правки фильтра не меняют данные экспортируемой таблицы. Preview и typed refs раскрывают денежную сумму только вместе с независимо авторизованными кодом и scale валюты. Отсутствие валютной единицы не означает scale 2.
