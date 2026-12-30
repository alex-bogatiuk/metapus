# Движок проведения

> **TL;DR:** Документ предоставляет движения через source-интерфейсы; Posting Engine координирует блокировки, validators, recorders и сохранение статуса в общей транзакции.
> **Тип:** Concept
> **Аудитория:** Developer
> **Связанные:** [Транзакции](transactions.md), [Новый документ](../howto/new-document.md)

## 1. Visitor и recorder

`posting.Postable` определяет ID, тип, версию проведения, проверки и переходы состояния. `RegisterVisitor.CollectMovements` извлекает движения у документов с поддерживаемым интерфейсом источника. Все регистры хранят собранные движения в `MovementSet` под ключом регистра. `SetMovements` заменяет движения, а `nil` или пустой срез, массив или карта удаляют ключ. `Movements` возвращает движения регистра, а `Registers` перечисляет ключи регистров с движениями в отсортированном порядке.

Действующие crypto sources: CryptoBalance, CryptoMerchantBalance, CryptoFee, CryptoPlatformCost, CryptoProviderBalance, CryptoReceiptSuspense. Регистр со своим visitor подключается через `AddVisitor` и `AddRecorder`. Имя visitor должно быть уникальным в движке. Повтор имени при установке дополнительного visitor или при конфликте с планирующим visitor вызывает панику при сборке движка. Регистры конфигурации собираются модулем `posting.Module` (криптоконфигурация: [`cryptoregisters`](../../configurations/crypto/infrastructure/crypto/cryptoregisters/module.go)), который HTTP-сервер получает через `RouterConfig.PostingModules`, а воркер вызывает напрямую. PostgreSQL-репозитории криптовых регистров находятся в `storage/postgres/crypto_register_repo`.

### Декларативные регистры

Регистр, которому хватает измерений, ресурсов, реквизитов и остатков, объявляется без visitor, recorder и репозитория ([`internal/domain/registers/accumulation`](../../internal/domain/registers/accumulation/schema.go)). Конфигурация описывает структуру движения: она встраивает `entity.MovementBase`, а поля помечены `register:"dimension"`, `register:"resource"` (`types.Quantity` или `types.MinorUnits` с `currency=<колонка валюты>`) и `register:"attribute"` ([измерения и реквизиты](#измерения-и-реквизиты)). Каждому полю нужны теги `db` и `json` с явным именем, например `db:"organization_id" json:"organizationId,omitempty"`. JSON-имя до запятой используется в метаданных и CEL. Оно должно быть уникальным среди всех полей движения и не совпадать с JSON-именами полей `entity.MovementBase`. Имя `recorder` зарезервировано и для JSON, и для колонки. `accumulation.New[M](Definition{Key, Label, Table, Kind})` проверяет описание при старте, `Registry.RegisterAccumulation` привязывает регистр к хранилищу PostgreSQL. Документ реализует `accumulation.Source`: `RegisterMovements(ctx, out)` вызывает `Receipt`, `Expense` или `Turnover` регистра.

- Один `accumulation.Visitor` собирает движения всех декларативных регистров документа и раскладывает их по ключам регистров в `MovementSet`. Установщики подключают его в планирующий слот движка, где он вызывается один раз за проведение. Ставить его через `AddVisitor` нельзя: `AddVisitor` — для отдельных регистров со своим visitor, а дубликат имени вызывает панику при сборке движка. После модели документа общий visitor вызывает источники надстройки и на каждой записи проверяет владельца регистра. Платформа заполняет регистратор, версию `PostedVersion+1` для движений накопления и период (дату документа, если движение не задало свой).
- Каждый регистр — свой `RegisterRecorder` и `MovementProvider`. Перепроведение удаляет движения прежних версий, остатки ведут общие statement-триггеры `sys_accumulation_balances` (платформенная миграция `00005`); UPDATE движений запрещён.
- Сервер подключает регистры собранного реестра через `InstallRegisters` (`routes_documents.go`). Та же функция доступна воркерам и тестам в `pkg/sdk/http/v1`.
- Миграция тенанта сверяет таблицы регистра с объявлением (`migration.CheckAccumulationRegisters`): колонки, типы, NOT NULL, первичный ключ остатков и триггеры. При расхождении она останавливается и показывает ожидаемый SQL (`migration.AccumulationDDL`).
- Запросы: `Balances` (текущие из таблицы остатков), `BalancesAt` (сумма движений до момента), `Turnovers` (изменение за полуинтервал периода), фильтр — по колонкам измерений.
- **Сверка и пересчёт остатков.** Триггеры держат остатки в согласии с движениями, но правка таблиц в обход проведения может его нарушить. Системный администратор сверяет их на странице «Администрирование → Диагностика и обслуживание» ([`registermaintenance`](../../internal/application/registermaintenance/service.go), [`integrity.go`](../../internal/infrastructure/storage/postgres/register_repo/integrity.go)):
  - `GET /system/diagnostics/registers/integrity` сравнивает остатки с суммой движений и перечисляет до 50 расхождений на регистр, `?register=<ключ>` проверяет один регистр. Проведение при этом не ждёт. Нулевая строка и отсутствие строки значат одно и то же, расхождением это не считается. Примеры расхождений видит только администратор без ограничений профиля безопасности, остальные — их число.
  - `POST /system/diagnostics/registers/:key/rebuild` записывает остатки, которые расходятся с движениями, и удаляет ненулевые остатки там, где движения дают ноль. Верные строки он не трогает. Это аварийное действие: нужны флаг `isAdmin` или роль `admin` (`RequireSystemAdmin`) и повторное подтверждение входа (step-up). Сверке и статистике хватает права `system:admin`. Пересчёт блокирует запись в таблицы регистра: пока он суммирует движения, проведение по этому регистру ждёт. Перепроведение и отмена ждут у любого документа: движок снимает движения во всех регистрах. Каждую из двух таблиц пересчёт ждёт не дольше 500 мс, потом отступает с ответом 409, чтобы за ним не росла очередь проведений.
  - `POST /system/diagnostics/registers/analyze` обновляет статистику планировщика (`ANALYZE`) по таблицам всех регистров накопления.
  - Пересчёт записывается в журнал событий той же транзакцией: не записано событие — остатки не меняются. Обновление статистики тоже записывается, но `ANALYZE` откатывается не полностью.
- **Чтение регистра пользователем.** Отчёты и вкладка «Движения» документа читают регистр по праву `register:<ключ>:read` ([отчёты](reporting-system.md#регистры-накопления-как-источник), [права](auth-security.md)).
  - `Definition.RLSDimensions` связывает измерение RLS профиля со ссылочным измерением регистра, например `{settlement_parties.OrganizationDimension: "organization_id"}`.
  - Без этого поля RLS регистр не ограничивает.
  - `New` проверяет, что колонка — ссылочное измерение, и паникует, если это не так.

#### Измерения и реквизиты

```go
type Movement struct {
    entity.MovementBase
    CustomerID id.ID            `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty" register:"dimension"`
    Document   entity.TypedRef  `db:"document" json:"document" meta:"label:Документ расчётов,refs:goods_issue" register:"dimension,optional"`
    Due        types.Date       `db:"due" json:"due" meta:"label:Срок оплаты" register:"dimension,optional"`
    CurrencyID id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
    Amount     types.MinorUnits `db:"amount" json:"amount" meta:"label:Долг" register:"resource,currency=currency_id"`
    Operation  Operation        `db:"operation" json:"operation" meta:"label:Операция" register:"attribute"`
}
```

Измерение и реквизит — это ссылка (`id.ID` с `meta:"ref:…"`), [составная ссылка](#составные-ссылки) (`entity.TypedRef`), календарный день (`types.Date`), строка или перечисление.

- **Измерение делит остаток.** По нему ведутся остатки, обороты и месячные итоги, по нему отбирают.
- **Измерение заполнено всегда**, если у него нет опции `optional`. Движение с пустым измерением отклоняет проведение: «Долги»: не заполнено измерение «Покупатель»». Измерение с [функциональной опцией](configuration-layers.md#опции-полей-и-измерений-срез-032) (`meta:"option:…"`) может быть пустым и без `optional`: при выключенной опции его нечем заполнить. Измерение валюты суммы необязательным не бывает.
- **Реквизит поясняет движение и остаток не делит**: вид операции, основание, комментарий. Он хранится только в таблице движений, может быть пустым и опций не принимает. Реквизит виден в «Движениях документа», отчётах вида `ViewMovements` и расшифровке суммы. Отобрать по нему остатки нельзя.

Колонки регистра остаются `NOT NULL`. Пустое значение хранится как нулевой UUID, пустая строка, `0001-01-01` или пустая пара, поэтому ключ остатка и блокировки работают с ним как с любым другим. В Go это нулевое значение типа: `accumulation.Filter{"due": types.Date{}}` находит остатки без срока. Пользователь видит «—», отчёт получает `NULL`.

Значение перечисления, зарегистрированного через `metadata.RegisterEnum`, показывается по подписи в движениях, отчётах, выгрузке и сообщении о нехватке остатка.

#### Месячные итоги исторических остатков

Для регистра остатков владелец может включить `accumulation.Definition.MonthlyTotals`. В миграции регистра появляются таблица границ (`*_months`), накопленные итоги (`*_month_totals`) и журнал изменений (`*_month_dirty`). Пилот включён для `stock` в «Торговле». `migration.CheckAccumulationRegisters` проверяет таблицы, ключи, каскадное удаление и триггеры инвалидации.

Каждый итог хранит остаток строго до начала месяца в UTC по полной комбинации измерений и всем ресурсам. Ресурсы в итогах имеют тип `numeric` для точного суммирования промежуточных значений. Остаток на момент T равен итогу на последней пригодной границе M плюс движения на [M, T). Даты отчётов по-прежнему интерпретируются в часовом поясе тенанта. Для входящего остатка берётся граница на начало периода отчёта, а приход и расход считаются из движений за период.

Триггеры вставки и удаления движений в той же транзакции добавляют в журнал первую затронутую границу. Перепроведение учитывает как удалённые, так и новые движения. Фоновый worker раз в минуту строит до 12 границ на регистр отдельными repeatable-read транзакциями под advisory lock. При конкурентной записи события за пределами снимка остаются в журнале. Читатель в одном SQL-снимке проверяет границу по журналу и при необходимости использует более раннюю границу или прямое суммирование. Пересчёт возобновляется с последней пригодной границы после перезапуска worker.

Текущие остатки сохраняют чтение из `*_balances`. Обороты без входящего остатка и расшифровка остаются выборкой движений. Для отчётов с CEL-правилами на движения выполняется обычное авторизованное суммирование. RLS по измерениям применяется к обеим веткам исторического агрегата, FLS и доступ к валютам регулируются стандартным механизмом отчётов.

#### Суммы в валюте учёта (срез 033)

Начиная с SDK 8.2.0 в движение регистра накопления или запись регистра сведений можно один раз встроить `accounting.Unit` из `pkg/sdk/registers/accounting`. Все денежные ресурсы с `currency=accounting` в одной строке используют общий `AccountingCurrencyID`.

```go
type Movement struct {
    entity.MovementBase
    accounting.Unit
    CurrencyID id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
    Amount     types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма" register:"resource,currency=currency_id"`
    Accounted  types.MinorUnits `db:"accounted" json:"accounted" meta:"label:Сумма учёта" register:"resource,currency=accounting"`
}
```

**Подготовка документа.** В адаптере конфигурации `catalog_repo.AccountingCurrency(ctx)` из `pkg/sdk/postgres/catalog_repo` читает базовую валюту текущего тенанта. Если она не задана, метод возвращает ошибку. Конфигурация выбирает валюту учёта, источник и дату курса. Для повторяемости проведения сохраните в документе валюты и сумму оценки либо данные для её воспроизведения.

**Пересчёт.** `accounting.Convert(amount, source, target, quote)` принимает минимальные единицы, две `exchange_rate.CurrencyRef` и прямую котировку `*exchange_rate.Quote`. Для одинаковых валют передайте `nil`. Для разных валют должны совпасть направление котировки и точность обеих валют. Умножение на курс и деление на кратность выполняются точно. Результат округляется один раз до минимальной единицы цели, половины от нуля. Метод возвращает ошибку при отсутствии необходимого курса, недопустимой кратности или выходе за границы `int64`. Диапазон точности `accounting.Convert` — `0..18` знаков (покрывает как валюты `cat_currencies`, так и криптотокены `cat_tokens`); в справочнике `cat_currencies` точность ограничена `0..9`.

С SDK 20.14.0 `accounting.ConvertVia(amount, source, target, common, from, to)` принимает две котировки к одной общей валюте из одного источника. Для стороны, совпадающей с общей валютой, передайте `nil`. Прямое направление использует `Convert`, обратное и перекрёстное — точное отношение двух курсов с учётом кратностей и однократное округление до точности цели. При одинаковых валютах обе котировки должны быть пустыми. Дату, актуальность и сохранение наблюдений определяет вызывающая сторона. [Пример заказа поставщику](../trade/architecture.md#закупочные-цены-и-курс).

```go
converted, err := accounting.Convert(amount, source, target, quote)
if err != nil {
    return err
}
reg.Receipt(out, Movement{
    Unit:       accounting.Unit{AccountingCurrencyID: target.ID},
    CurrencyID: source.ID,
    Amount:     amount,
    Accounted:  converted,
})
```

**Хранение и чтение.** В регистре накопления `accounting_currency_id` входит в измерения и ключ остатка. В регистре сведений это ссылочный ресурс, ключ записи сохраняется. Генератор DDL создаёт внешний ключ на `cat_currencies(id)`, миграция проверяет его. Для импорта регистра сведений передайте валюту учёта и уже рассчитанное значение. Для любого движения с такими ресурсами ID валюты обязателен, включая нулевые суммы.

[Отчёты и итоги](reporting-system.md#свёртка-и-нулевые-строки) используют сохранённую валюту строки. Её код и точность берутся из справочника валют по правилам чтения. Смена базовой валюты не пересчитывает прежние движения. Изменение `DecimalPlaces` существующей валюты запрещено в `currency.Service.Update`, чтобы сохранённые в минимальных единицах суммы не меняли экономический масштаб. Правила перехода на другую валюту, переоценка и курсовые разницы входят в [задачи конфигураций](../automotive/accounting-amount-followups.md).

#### Контроль отрицательных остатков и резервы

`Definition.NonNegative: true` запрещает проведению, перепроведению и отмене проведения уводить ресурс регистра остатков ниже нуля ([`control.go`](../../internal/domain/registers/accumulation/control.go)).

- Установка регистров добавляет в движок один контролёр декларативных регистров накопления — `RegisterRecorder`, который реализует `posting.PostingController`. Движок вызывает `BeginControl` в транзакции после блокировок ресурсов и до сторно, а возвращённую проверку — после записи всех регистров (при отмене проведения — после удаления движений).
- `BeginControl` находит комбинации измерений, которые документ двигал (суммы его текущих движений) и будет двигать (тот же набор, который затем записывают recorder), и берёт на каждую `pg_advisory_xact_lock`. Ключи всех регистров сортируются вместе, поэтому два проведения не ждут друг друга по кругу. Блокируются комбинации всех регистров остатков, а не только контролируемых: строки остатков потом пишут триггеры, и порядок их блокировок тоже должен быть общим.
- Проверка читает остатки этих комбинаций и отказывает, если ресурс ниже нуля **и** документ его уменьшил (новое движение меньше прежнего). Приход в уже отрицательный остаток проходит.
- Ошибка — `apperror` с кодом `INSUFFICIENT_BALANCE` (422), сообщением «Недостаточно остатка: «Запасы», Склад «Основной», Номенклатура «Масло 5W-30»: Количество — в наличии 3, требуется 5, не хватает 2» и деталью `shortages` (`[]accumulation.Shortage`). Ссылки называет `RefResolver` платформы с правами пользователя (`Register.BindNames`, сервер привязывает его сам); без него в сообщении ID. Суммы показываются в единицах валюты, если валюта — измерение регистра.
- Количества в сообщении — то, что пользователю нужно, чтобы исправить документ, поэтому правило «без балансов в ответе клиенту» здесь сознательно не применяется. Регистр с остатками, которые пользователю видеть нельзя, не должен быть `NonNegative` с этим сообщением.

Резерв — это измерение, а не отдельный механизм, как в УНФ (`Запасы` с измерением `ЗаказПокупателя`). Измерение «заказ» необязательное (`register:"dimension,optional"`): оно пустое у свободного остатка и указывает заказ у зарезервированного. Резервирование — расход со свободного и приход на заказ. Продажа без заказа берёт свободный остаток и не может взять чужой резерв. Продажа по заказу берёт его резерв. Тест [`accumulation_control_integration_test.go`](../../internal/infrastructure/storage/postgres/register_repo/accumulation_control_integration_test.go) проверяет такой регистр, приход в отрицательный остаток и одновременную продажу последних единиц.

#### Свой контроль регистра

`Register.Control(check)` даёт регистру правило о том, что проведение оставляет, рядом с `NonNegative`. Проверка выполняется там же: в транзакции каждого проведения, перепроведения и отмены проведения, которые двигают регистр, после записи всех регистров и при взятых блокировках комбинаций. Она получает проводимый документ (при отмене проведения — как он записан) и строки остатков этих комбинаций. Ошибка отказывает проведению целиком. Сначала проверяется `NonNegative`. Повторный вызов заменяет проверку. Так «Торговля» держит закрытый заказ без ожидания и без резерва ([`customer_order/closed.go`](../../configurations/trade/domain/documents/customer_order/closed.go)). Документ, который ещё не записан (строка документа пишется после проверок), правило должно брать из самого документа, а не из базы.

Ограничения: одна блокировка на комбинацию, поэтому документ на тысячи разных комбинаций занимает столько же записей в общей таблице блокировок PostgreSQL (`max_locks_per_transaction`). Формулы между регистрами («остаток склада минус резервы другого регистра») нет — свободный остаток держится в одном регистре.

### Регистры сведений

Регистр сведений объявляется так же, как регистр накопления ([`internal/domain/registers/information`](../../internal/domain/registers/information/schema.go)): структура записи встраивает `information.RecordBase` и помечает поля `register:"dimension"` (ссылка, составная ссылка, `types.Date` или строка) и `register:"resource"` (те же типы, `bool`, `types.Quantity`, `types.MinorUnits` с `currency=<колонка>`). Тег `json` обязателен: это имя поля в метаданных и CEL. Измерение обязательно, если у него нет опции `optional`. Составной ссылке среди ресурсов `optional` тоже разрешает быть пустой, остальные ресурсы могут быть пустыми всегда. `information.New[R](Definition{Key, Label, Table, Periodicity, Mode})` проверяет описание при старте, `Registry.RegisterInformation` привязывает хранилище. Право на чтение у регистра своё или общее с другим объектом (`ReadWith`), [как выбрать](auth-security.md#регистры-сведений).

| | |
|---|---|
| Периодичность | `NonPeriodic` (одна запись на комбинацию измерений), `Second`, `Day` (период приводится к началу дня в [поясе клиента](settings-system.md#часовой-пояс)) |
| `Independent` | пишет код: `Set` заменяет запись с тем же периодом и измерениями, `Delete` удаляет |
| `Recorder` | пишет проведение: документ — тот же `accumulation.Source`, вызывает `Register.Record(out, rec)`; период — дата документа. Перепроведение заменяет записи, отмена удаляет, записи видны в «Движениях документа». Две записи с одним ключом от разных документов — ошибка `DUPLICATE_ENTRY` |
| Запросы | `SliceLast(at, filter)` — срез последних на момент, `Records(filter, from, to)`, `RecordsOf(recorder)`. Фильтр — измерения и индексированные ресурсы |
| Индексы | Опция `index` у ссылочного, строкового поля или даты (`register:"resource,index"`) создаёт индекс по нему. Условие на ресурс в `SliceLast` относится к записи, действующей на момент: если значение позже сменилось, комбинация не попадёт в срез. Индекс находит комбинации, у которых значение было, срез берётся только по ним. Первое измерение непериодического регистра уже ведёт первичный ключ, поэтому опция у него — ошибка описания |
| Таблица | одна, `Table`: период, регистратор (для `Recorder`), измерения, ресурсы, первичный ключ — период и измерения, индекс по каждому полю с `index`. SQL печатает `migration.InformationDDL`, миграция тенанта сверяет таблицу с объявлением (`CheckInformationRegisters`): индекс поля должен начинаться с него, быть полным (без `WHERE`) и действующим |

У независимого регистра `Definition.Import: true` включает [загрузку из файла](data-import.md#регистры-сведений-из-файла). Его `Set` и `Delete` держат разделяемую блокировку регистра в транзакции записи. Во время применения файла воркер держит исключительную блокировку. Обычная запись ждёт до 10 секунд (либо до более короткого `lock_timeout` вызывающей транзакции), затем возвращает 409 `IMPORT_IN_PROGRESS`.

Рекомендуется объявлять FK на справочники в миграции регистра. Ссылочный ресурс на справочник, который часто удаляют, стоит индексировать: план удаления и «Найти ссылки» ищут записи по этому полю. План удаления ищет все объявленные ссылки регистров сведений. Для `Set` и записи регистратора внешние ключи также защищают от появления ссылки между планированием и фактическим удалением. [Удаление помеченных объектов](marked-deletion.md#2-откуда-берутся-ссылки)

Записи `Recorder`-регистров собирает тот же visitor, что и движения регистров накопления (`accumulation.Collect`). Источники документа и надстройки заполняют регистры обоих видов за один сбор.

Пока нет ресурсов-дат и чисел без единиц.

### Просмотр и правка записей

«Администрирование → Регистры» (`/registers`) перечисляет регистры накопления и сведений, которые пользователь может читать. Страница `/registers/<ключ>` есть у каждого регистра из метаданных, объявлять её не нужно.

- **Просмотр.** Записи подгружаются при прокрутке, сначала новые. Отбор — по любому полю, порядок — только по периоду. Двойной щелчок открывает документ-регистратор, а если его нет или он недоступен — саму запись. Кто что видит — [права](auth-security.md#экран-регистра).
- **Правка.** `information.Definition.Editable: true` разрешает добавлять, менять и удалять записи вручную и вводит право `register:<ключ>:update`. Объявить так можно только независимый регистр со своим правом на чтение (без `ReadWith`). Записи, которые сделал документ, меняет только он. В [автосервисе](../../configurations/automotive/domain/registers/maintenance/records.go) так ведутся нормы, тарифы и состав ТО.
- **Одновременная правка.** Клиент присылает запись, которую менял. Если её уже изменили или удалили, сервер возвращает `409` и ничего не пишет.
- **Журнал.** Каждая правка попадает в журнал событий со старыми и новыми значениями в той же транзакции: `register.create`, `register.update`, `register.delete`.

| Метод | Путь | Что делает |
|---|---|---|
| `GET` | `/registers/:key/records` | Страница записей. Курсор — ключ записи |
| `GET` | `/registers/:key/records/count` | Число записей по отбору |
| `POST` | `/registers/:key/records/changes` | `{original, record}`: без `original` добавляет, без `record` удаляет, с обоими заменяет |

Страницы читаются по индексу: у регистра сведений это первичный ключ, у регистра накопления — `idx_<таблица движений>_period (period, line_id)`. Его печатает `migration.AccumulationDDL`, он нужен каждому регистру.

## 2. Транзакционная граница

1. Сервис проверяет CEL-правило `post`, затем движок вызывает `Postable.CanPost` перед своим `RunInTransaction`. `CanPost` проверяет состояние документа и вызывает `Validate`. Эти проверки работают без обращения к БД. Вызывающий сервис уже может держать внешнюю транзакцию.
2. Engine получает `tx.Manager` из context, открывает/переиспользует транзакцию и берёт document advisory lock. Затем он загружает сохранённый документ через `load` вызывающего: признак перепроведения и прошлая posted version берутся из базы, а не из переданной модели.
3. `PostingResourceLocker` recorders выполняется до evidence validators и reversal. CryptoBalanceRecorder через storage port блокирует объединение исходных и новых wallets; PostgreSQL adapter берёт все owner/network AML scopes по merchant/network/token, затем catalog wallets по ID. Source generators вызываются для планирования ресурсов без записи и должны быть чистыми. Декларативный visitor собирает движения с датой документа, контролёр по этому набору блокирует комбинации остатков. После этого `ValidateInTransaction` проверяет durable evidence.
4. При repost вызываются `ReverseMovements` всех recorders. Остальные visitors дополняют собранный декларативный набор.
5. Перед записью движок сверяет окончательный набор: движения регистров, собранные планирующим visitor, не должны измениться после планирования контроля. У каждого движения должны совпадать `recorder_id`, `recorder_type` и новая posted version, у записи регистра сведений — `recorder_id` и `recorder_type`. Подготовки движений между сбором и записью нет.
6. `PostingValidator.ValidateBeforePost` проверяет balance constraints. Crypto register repositories сортируют ключи и берут resource locks; crypto balance — wallet/token, merchant balance — merchant/token.
7. Recorders сохраняют движения; `MarkPosted` увеличивает posted version, callback repository сохраняет документ. Ошибка откатывает всю операцию.
8. Надёжная реакция на проведение использует событие `posted` в outbox. `AutoDocument` и собственные регистрации с `WithOutboxEvents` записывают его в транзакции проведения. Для локального коллбэка сервис, команда или `RegisterRecorder` регистрируют `tx.OnCommit` из активной транзакции. Коллбэк выполняется после внешнего commit.

Конфигурации и надстройки подключают проверки с чтением БД через `Engine.ValidateInTransaction` в модулях `Server.PostingModules`.

Default PostgreSQL TxManager использует **read committed**; repeatable read/serializable задаются явно соответствующим scenario. Вложенный вызов не может незаметно ослабить обязательную изоляцию. RPC, Vault signing, broadcast и доставка выполняются вне короткой DB-транзакции.

## 3. Режим движений при перепроведении

Режим закреплён за конфигурацией решением архитектора:

- **Торговля и автосервис** (`trade`, `automotive`) — всегда перезапись, для всех документов. Возврат или корректировка здесь — отдельный документ со своими движениями, а не сторно прежних.
- **Криптопроцессинг** (`crypto`) — сторно финансовых движений.

Для новой конфигурации режим выбирает архитектор. Исполняет его recorder регистра в `ReverseMovements`.

| Режим | Прежние движения | Где |
|---|---|---|
| Перезапись, как в 1С (по умолчанию) | удаляются, записываются новые; прежние суммы в регистре не сохраняются | все декларативные регистры |
| Сторно (append-only) | остаются, добавляются обратные и новые | ручной recorder; сейчас — финансовые регистры крипто |

### Неизменяемый crypto ledger

Финансовые crypto movements запрещают **UPDATE и DELETE**. Register service reversal вызывает `AppendReversalsByRecorder`: добавляет противоположные движения, сохраняя исходную историю. Repost затем добавляет новое поколение. SQL guards и triggers поддерживают этот контракт и агрегированные balances.

`UnpostGuard.CanUnpost` может запретить отмену проведения конкретного документа с подтверждённым сетевым расчётом. Коррекция внешнего факта тогда выполняется новым компенсирующим документом.

`CryptoCustodyReceipt` — системный неизменяемый документ. Intake создаёт physical receipt и suspense receipt со стабильными line IDs. Application service коммитит recognition, audit и posted outbox в той же транзакции. Deferred SQL constraints отклоняют неполный набор. Распределение и компенсации идут через отдельные финансовые документы. См. [контракт входящего учёта](../crypto/crypto-inbound-provider-accounting-design.md).

CryptoPayment не двигает custody: проведение распределяет его receipt (невыясненные −gross, мерчант +net, комиссия +fee по замороженному снимку тарифа). Следующее поколение сохраняет economics/fee и допускается только после полного сторно всех трёх регистров. Неполный unpost, relabel recorder и неверные reversal dimensions запрещены SQL.

CryptoSweep: на broadcast не генерируют CryptoBalance movements. PostingEngine фиксирует snapshot ресурсных расходов; `posted` не означает final principal. Final settlement записывает по две exact principal lines на строку через [SweepCustodyRepo](../../configurations/crypto/infrastructure/storage/postgres/crypto_repo/sweep_recognition.go), с одним shared registry owner, immutable binding, normalized fee/cost и outbox в общей транзакции. Source attempt/wallet завершаются только после этого. Generic reversal/repost и новые поколения запрещены SQL до explicit recovery workflow. При revert создаётся только фактический network fee, без principal и storno.

TreasuryWithdrawal: не генерирует physical principal и platform revenue expense на broadcast. PostingEngine сохраняет состояние; wallet/revenue reservations остаются active. Final settlement выполняет exact expense set через [TreasuryCustodyRepo](../../configurations/crypto/infrastructure/storage/postgres/crypto_repo/treasury_recognition.go) вместе с registry, fee/cost, binding/outbox и consumption резервов. Revert освобождает principal/revenue и учитывает actual fee. Generic repost/unpost/новый generation закрыты SQL.

CryptoWithdrawal: на broadcast не создаёт physical principal или fee income, principal reserve остаётся active. WithdrawalRequest сохраняет единственный original debit-first расход. Final proof и [WithdrawalCustodyRepo](../../configurations/crypto/infrastructure/storage/postgres/crypto_repo/withdrawal_recognition.go) обеспечивают principal/fee/reserve/outbox set и binding к merchant debit. Revert возвращает merchant amount без physical principal/storno; AML refund ограничен отказавшей строкой. Generic reversal/repost закрыт.

## 4. Batch operations

Generic handler поддерживает batch-action и batch-action-by-filter только при соответствующих capabilities. Выбранные ID ограничены 500, virtual selection — 100000. Каждый документ выполняется отдельно; ошибка одного не откатывает остальные. `batchConcurrency` читается из tenant settings и ограничивается размером pool. Маршрут `batch-action` по выбранным ID всегда возвращает JSON `BatchActionResponse`. Для `batch-action-by-filter` интерфейс запрашивает SSE с заголовком `Accept: text/event-stream`. При точном совпадении значения заголовка один writer отправляет события прогресса. При любом другом значении и при отсутствии заголовка этот маршрут возвращает JSON `BatchActionResponse`.

## 5. Debit-first и исходящие операции

`WithdrawalRequest` списывает merchant balance при создании, до approval/chain execution. Так параллельные заявки не расходуют одно обязательство дважды. Исполняющий `CryptoWithdrawal` не создаёт второго merchant debit. CryptoWithdrawal фиксирует physical principal только при final independent proof, actual network fee — через ChainSettlement; доход комиссии вывода не создаётся.

Отклонение/доказанный окончательный отказ компенсирует debit по workflow. Неопределённый chain outcome не означает безопасную отмену. AML withdrawals дополнительно хранят class-specific source lines, risk acceptance, partial settlement и cancellation facts; см. [AML outbound](../operations/crypto-aml-outbound.md).

ID документа выделяется Go-кодом до проведения; движения используют тот же recorder ID. Обход repository не разрешает генерировать другой UUID в INSERT.

Processing fee — выручка; `chain_resource_rent` и `chain_network_fee` — platform costs. Resource spend/JIT principal не превращаются в merchant debit или fee income. Типы и связь с settlement задаёт конкретный документ.

## 6. CryptoNetworkOperation и ручная учётная коррекция

`CryptoNetworkOperation` проводится только после financially final receipt и
реализует два источника движений:

| Регистр | Движение `wallet_activation` |
|---|---|
| `reg_crypto_balance_movements` | расход native token по `sourceWalletId` |
| `reg_crypto_platform_cost_movements` | расход `chain_network_fee`, `purpose=activation`, `provider=chain`, `external_order_id=txHash` |

При нулевой фактической комиссии документ проводится без движений. Reverted
транзакция тоже проводится на фактически списанную сетью комиссию.

Документ проводится один раз координатором активации в период финальности
вместе с признанной сетевой комиссией. Пользовательского изменения,
распроведения и перепроведения нет; `CanUnpost` всегда отклоняет команду.

---

## Файловая карта
```path
internal/domain/posting/engine.go   — Координатор транзакции проведения
internal/domain/posting/visitor.go  — Сбор движений из документов
internal/domain/posting/recorder.go — Запись движений в регистры
internal/domain/registers/accumulation/ — Декларативные регистры: описание, visitor, recorder, контроль остатков, запросы
internal/domain/registers/information/ — Регистры сведений: описание, запись, срез последних
internal/infrastructure/storage/postgres/register_repo/information.go — Хранилище регистров сведений
internal/infrastructure/storage/postgres/register_repo/accumulation.go — Хранилище декларативных регистров
internal/infrastructure/storage/postgres/migration/accumulation.go — Сверка таблиц регистров при миграции тенанта
configurations/crypto/domain/registers/cryptoposting/ — Visitor/Recorder криптовых регистров (конфигурация, подключается при сборке движка)
internal/infrastructure/http/v1/handlers/document.go — SSE Batch processing
configurations/crypto/domain/registers/crypto_merchant_balance/service.go — CheckAndReserveMerchantBalance + StornoMovements
configurations/crypto/domain/registers/crypto_balance/service.go — CheckAndReserveCryptoBalance
configurations/crypto/domain/registers/crypto_platform_cost/service.go — Запись platform expense movements
configurations/crypto/domain/documents/crypto_network_operation/model.go — источники движений активации
internal/domain/strict_document.go — защита ручной коррекции
configurations/crypto/application/outboundapp/ — сценарии outbound, confirmation/replacement и ресурсов
configurations/crypto/infrastructure/storage/postgres/outbound_repo/ — резервы hot wallet, claims и атомарный settlement
configurations/crypto/infrastructure/crypto_worker/ — планирование и сборка зависимостей
```

## Связанные документы
- [transactions.md](transactions.md) — детализация механизмов блокировок (Resource Ordering)
- [crypto-processing.md](crypto-processing.md) — §3.5 WithdrawalRequest (debit-first use case)

## Custody loss (85)

CryptoCustodyAdjustment сохраняет maker/checker и PostingEngine visitors, но PrepareCustodyAdjustmentForPosting заранее закрепляет proven outgoing effect. Оба генератора возвращают стабильные отдельные IDs с одним admission period. SQL требует полный principal/loss-cost/audit/reconciliation/outbox set в одном transaction. Без независимого proof, с managed recipient, ожидаемой signed execution либо prior owner новое проведение закрыто. Generic reversal principal и loss cost запрещён.

## Network fee recognition

При независимом fee recognition CryptoNetworkOperation использует stable expense/cost IDs, общий FinalizedAt и reservation reference. FeeBudget сохраняет proof/binding/normalized components/outbox в transaction координатора; PostingEngine записывает единственную пару native expense/platform cost. При нуле денежных строк нет. Generic unpost и reversal признанной комиссии закрыты до отдельной compensation-команды. Legacy документы без fee reservation reference сохраняют прежние generators и workflow.

## Составные ссылки

Измерение `entity.TypedRef` с тегом `meta:"refs:goods_issue|cash_receipt"` занимает две колонки `<col>_type TEXT NOT NULL` и `<col>_id UUID NOT NULL`. В `accumulation.Filter` передайте по имени поля пару или срез пар. Фильтр по `<col>_type` принимает имя сущности. Пары сравниваются целиком. Пустая пара допустима только в реквизите и в измерении с `optional`, хранится как пустой тип и нулевой UUID и находится фильтром `entity.TypedRef{}`.

При проведении сервис читает сохранённые `posted` и `posted_version` в транзакции. При перепроведении движок снимает прежние движения. После сохранения он сверяет записанные движения с сохранённой шапкой и строками. Разрешены ссылки на сам регистратор и значения его составных полей. Регистратор определяется по `recorder_id`. Сервер выдаёт UUIDv7 через `id.New()` независимо от типа документа, клиент не назначает ID.

Для таких регистров генератор передаёт триггеру четвёртый аргумент `drop_zero`. После вставки или удаления движений исчезают затронутые итоги с нулём по всем ресурсам. Отсутствие строки означает ноль. Обычные регистры сохраняют нулевые строки.

### Сверка движений по коду

В [trade](../trade/architecture.md#маркировка-в-базе-1400) проверка идентификаторов упаковок и запись событий проходят внутри транзакции проведения и отмены. Ошибка откатывает документ вместе с движениями. Вскрытие в надстройке меняет только состояние тары. Проверки оборудования и обмен ЭДО выполняются отдельно от складской транзакции.
