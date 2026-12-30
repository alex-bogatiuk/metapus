# Структура метаданных Metapus

> **TL;DR:** Объекты текущей конфигурации в терминах 1С: справочники, документы, табличные части, регистры, перечисления, настройки и отчёты.
> **Тип:** Reference
> **Аудитория:** Developer, Analyst, AI-Agent
> **Схема:** миграции платформы `00001`–`00009` и крипто `00001`–`00004`. Ожидаемую версию платформы задаёт [ExpectedSchemaVersion](../internal/core/version/version.go). Custody-учёт описывает [00004_crypto_custody.sql](../db/configuration/crypto/00004_crypto_custody.sql).
> **Связанные:** [ROUTER.md](ROUTER.md), [Базовые сущности](systems/core-layer.md), [Проведение](systems/posting-engine.md).

## Содержание

- [Дерево конфигурации](#дерево-конфигурации)
- [Общие реквизиты и типы](#общие-реквизиты-и-типы)
- [Справочники](#справочники)
- [Подчинённые справочники](#подчинённые-справочники)
- [Документы](#документы)
- [Документы отдельных сценариев](#документы-отдельных-сценариев)
- [Регистры накопления](#регистры-накопления)
- [Регистры сведений](#регистры-сведений)
- [Индекс учётных событий](#индекс-учётных-событий)
- [AML и merchant custody](#aml-и-merchant-custody)
- [Перечисления](#перечисления)
- [Настройки — аналог констант](#настройки--аналог-констант)
- [Отчёты и варианты](#отчёты-и-варианты)
- [Обработки](#обработки)
- [Служебные объекты платформы](#служебные-объекты-платформы)
- [Источники и актуализация](#источники-и-актуализация)

Группировка соответствует понятиям конфигуратора 1С. Источник структуры — модели Go, регистрации объектов и SQL-миграции. Это описание текущей реализации, а не проект будущей конфигурации. Состав бизнес-справочников и документов общего реестра приведён полностью; технические регистры и подсистемы платформы перечислены обзорно.

Поле `Attributes` хранит произвольный JSON-объект без схемы в метаданных; пользовательские реквизиты как отдельные поля метаданных не поддерживаются. Формы, команды и права доступа имеют собственные контракты и здесь не разворачиваются в полный каталог.

## Дерево конфигурации

```text
Metapus
├── Справочники (13 объектов общего реестра)
│   ├── Контрагенты
│   ├── Организации
│   ├── Валюты
│   ├── Договоры
│   ├── Блокчейн-сети
│   ├── Токены
│   ├── Мерчанты
│   ├── Кошельки
│   ├── Аккаунты провайдеров ресурсов
│   ├── Источники курсов
│   ├── Аккаунты интеграций
│   ├── Пулы аккаунтов интеграций
│   └── Подключения RPC
├── Подчинённые справочники (отдельные API)
│   ├── API-ключи мерчантов
│   └── Webhook-подписки мерчантов
├── Документы (9 объектов общего реестра)
│   ├── Крипто-инвойс
│   ├── Крипто-платёж
│   ├── Заявка на вывод
│   ├── Крипто-вывод
│   ├── Крипто-свип
│   │   ├── Табличная часть: Кошельки
│   │   └── Коллекция модели: Расходы платформы
│   ├── Казначейский вывод
│   │   └── Коллекция модели: Источники комиссии
│   ├── Сетевая криптооперация
│   ├── Аренда TRON-ресурсов
│   └── Операция баланса провайдера
├── Документы отдельных сценариев
│   ├── Учётная криптокорректировка
│   ├── Корректировка хранения
│   ├── Пополнение сетевой комиссии
│   └── Платёжная ссылка
├── Регистры накопления
│   ├── Криптоостатки кошельков
│   ├── Крипторасчёты с мерчантами
│   ├── Криптокомиссии
│   ├── Расходы платформы
│   ├── Балансы провайдеров
│   └── Излишки и недостачи кошельков
├── Регистры сведений
│   ├── Курсы валют
│   ├── Соответствия валют источникам
│   ├── Настройки свипа по мерчанту и токену
│   ├── Тарифы комиссий
│   ├── Разрешённые адреса выводов
│   ├── Состав пулов интеграций
│   ├── Политики сетей и пулов кошельков
│   └── Технические регистры криптопроцессинга
├── AML и merchant custody
│   ├── Subjects, jobs, reports, decisions и risk projections
│   ├── Principal/fee inventory и operating resources
│   ├── Batches, merchant provisioning и pool policies
│   ├── Baselines, dispatch permits и withdrawal source lines
│   └── Testnet emulator, opening inventory и exact renewal
├── Перечисления
├── Настройки (аналог констант)
├── Отчёты
│   ├── Журнал документов
│   └── Сохранённые варианты
├── Обработки
│   ├── Поиск ссылок на объект
│   ├── Удаление помеченных объектов
│   └── Обработки базы и надстройки
└── Служебные объекты платформы
    ├── Пользователи, роли, профили безопасности
    ├── Автоматизация
    ├── Нумераторы и дополнительные реквизиты
    └── Уведомления, фоновые задания, аудит
```

## Общие реквизиты и типы

Имена в столбце «Поле модели / JSON» соответствуют Go-модели и её тегу `json`. `json:"-"` обозначает внутреннее поле, скрытое при сериализации модели. Фактический HTTP-контракт определяется DTO: присутствие поля в модели само по себе не разрешает его изменение через API. Указатель Go отмечен как nullable в модели; в HTTP поле с omission может отсутствовать вместо null. Точное присутствие и nullability определяют DTO, JSON facade и generated contract, а обязательность ввода — валидация.

| Тип | Значение |
|---|---|
| Ссылка / UUID | `id.ID` или `uuid.UUID`; идентификатор объекта. Основные идентификаторы создаются как UUIDv7 |
| Дата | `types.Date`; календарный день без времени и пояса, `"2026-12-31"` в JSON и `DATE` в базе ([правила](#даты-и-моменты)) |
| Дата и время | `time.Time`; момент времени, `TIMESTAMPTZ` в базе |
| Криптосумма | `types.RawAmount`; целое число минимальных единиц токена произвольной точности, в финансовых таблицах `NUMERIC(78,0)` |
| Денежная сумма | `types.MinorUnits`; целое число минимальных единиц валюты |
| Десятичное число | `decimal.Decimal`; например, курс `NUMERIC(38,18)` |
| Перечисление | Именованный строковый тип Go; варианты приведены в разделе перечислений |
| Структура / JSON | Составной реквизит или расширяемые данные |

### Даты и моменты

День, который назвал человек (срок договора, день рождения), — это `types.Date`. Момент, когда что-то произошло (дата документа, время записи), — `time.Time`. Срок договора «31.12.2026» одинаков в любом поясе, а момент полуночи в Москве — это 30 декабря 21:00 UTC. Если хранить день моментом, в другом поясе он сдвинется на сутки.

- **Метаданные:** `types.Date` — тип `date`, `time.Time` — `datetime`. В отборах списков и отчётах оба фильтруются по дням (`date`).
- **API:** поле `types.Date` принимает только `YYYY-MM-DD`, для момента вернётся 400.
- **Форма:** у дня выбор даты без времени. Даты из API читает [`calendar-date.ts`](../frontend/lib/calendar-date.ts): `new Date("2026-12-31")` в Америке показал бы 30 декабря.
- **День момента** зависит от [часового пояса клиента](systems/settings-system.md#часовой-пояс): `types.DateOf(t, loc)`, начало дня — `date.Start(loc)`.

### Реквизиты всех справочников и стандартных документов

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Ссылка | `ID` / `id` | UUID | — |
| Пометка удаления | `DeletionMark` / `deletionMark` | Булево | — |
| Версия | `Version` / `version` | Целое число | — |
| Дополнительные реквизиты | `Attributes` / `attributes` | Дополнительные реквизиты (JSON) | — |

### Стандартные реквизиты справочников

Дополняют общие реквизиты. Иерархия «группы и элементы» включена у контрагентов; остальные справочники общего реестра плоские. Наличие `ParentID` и `IsFolder` в базовой модели не включает иерархию автоматически: её объявляет `Definition.Hierarchy`.

Метаданные (`/meta/:name` и `/meta/entities`) публикуют иерархию справочника полем `hierarchy`:
- `type` — `groups_and_items` или `items_only`;
- `folderParentOnly` — родителем может быть только группа.

У плоского справочника этого поля нет. Реквизитов «Родитель» и «Группа» у него тоже нет — ни в метаданных, ни в API, ни в словарях FLS и CEL. У `items_only` нет «Группы». Правила записи держит репозиторий, через который пишут сервис, API и загрузка из файла:
- «Группа» задаётся при создании и потом не меняется;
- новым родителем не может стать запись, помеченная на удаление;
- плоский справочник не пишет ни родителя, ни признак группы.

Сервис справочника ещё проверяет, что новый родитель виден пользователю (RLS, CEL). Скрытый родитель отвечает так же, как несуществующий.

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Код | `Code` / `code` | Строка | — |
| Наименование | `Name` / `name` | Строка | — |
| Родитель | `ParentID` / `parentId` | UUID; допускает null в модели | Только у иерархического справочника; ответ несёт `parent: {id, name, code}` |
| Группа | `IsFolder` / `isFolder` | Булево | Только при «группах и элементах»; не меняется после создания |

### Стандартные реквизиты документов

Дополняют общие реквизиты. Организация не входит в базовый тип документа.

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Номер | `Number` / `number` | Строка | — |
| Дата | `Date` / `date` | Дата и время | — |
| Проведен | `Posted` / `posted` | Булево | — |
| Версия проведения | `PostedVersion` / `postedVersion` | Целое число | — |
| Основание | `Basis` / `basis` | `entity.TypedRef` | Объявляется в модели документа, который поддерживает ввод на основании |
| Комментарий | `Description` / `description` | Строка | — |

Аудит документа (`BaseDocument`):

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Дата создания | `CreatedAt` / `createdAt` | Дата и время | — |
| Дата изменения | `UpdatedAt` / `updatedAt` | Дата и время | — |
| Автор | `CreatedBy` / `createdBy` | Ссылка → Пользователи | — |
| Изменил | `UpdatedBy` / `updatedBy` | Ссылка → Пользователи | — |

## Справочники

### Контрагенты — `counterparty`

Модель: `Counterparty`. Таблица: `cat_counterparties`. Источник: [model.go](../internal/domain/catalogs/counterparty/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Тип | `Type` / `type` | Перечисление `counterparty.CounterpartyType` | — |
| Юр. форма | `LegalForm` / `legalForm` | Перечисление `counterparty.LegalForm` | — |
| Полное наименование | `FullName` / `fullName` | Строка; допускает null в модели | — |
| ИНН | `INN` / `inn` | Строка; допускает null в модели | — |
| КПП | `KPP` / `kpp` | Строка; допускает null в модели | — |
| ОГРН | `OGRN` / `ogrn` | Строка; допускает null в модели | — |
| Юр. адрес | `LegalAddress` / `legalAddress` | Строка; допускает null в модели | — |
| Факт. адрес | `ActualAddress` / `actualAddress` | Строка; допускает null в модели | — |
| Телефон | `Phone` / `phone` | Строка; допускает null в модели | — |
| Email | `Email` / `email` | Строка; допускает null в модели | — |
| Контактное лицо | `ContactPerson` / `contactPerson` | Строка; допускает null в модели | — |
| Комментарий | `Comment` / `comment` | Строка; допускает null в модели | — |

### Организации — `organization`

Модель: `Organization`. Таблица: `cat_organizations`. Источник: [model.go](../internal/domain/catalogs/organization/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Полное наименование | `FullName` / `fullName` | Строка; допускает null в модели | — |
| ИНН | `INN` / `inn` | Строка; допускает null в модели | — |
| КПП | `KPP` / `kpp` | Строка; допускает null в модели | — |
| ОГРН | `OGRN` / `ogrn` | Строка; допускает null в модели | — |
| Юридический адрес | `LegalAddress` / `legalAddress` | Строка; допускает null в модели | — |
| Фактический адрес | `ActualAddress` / `actualAddress` | Строка; допускает null в модели | — |
| Телефон | `Phone` / `phone` | Строка; допускает null в модели | — |
| Email | `Email` / `email` | Строка; допускает null в модели | — |
| Вебсайт | `Website` / `website` | Строка; допускает null в модели | — |
| Основная | `IsDefault` / `isDefault` | Булево | — |
| Руководитель | `Director` / `director` | Строка; допускает null в модели | — |
| Главный бухгалтер | `Accountant` / `accountant` | Строка; допускает null в модели | — |
| Плательщик НДС | `VatPayer` / `vatPayer` | Булево | — |

### Валюты — `currency`

Модель: `Currency`. Таблица: `cat_currencies`. Источник: [model.go](../internal/domain/catalogs/currency/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| ISO-код / тикер | `ISOCode` / `isoCode` | Строка; допускает null в модели | — |
| Цифровой код ISO (3 цифры) | `ISONumericCode` / `isoNumericCode` | Строка; допускает null в модели | — |
| Символ | `Symbol` / `symbol` | Строка; допускает null в модели | — |
| Знаков после запятой | `DecimalPlaces` / `decimalPlaces` | Целое число | — |
| Базовая | `IsBase` / `isBase` | Булево | — |
| Страна | `Country` / `country` | Строка; допускает null в модели | — |

### Договоры — `contract`

Модель: `Contract`. Таблица: `cat_contracts`. Источник: [model.go](../internal/domain/catalogs/contract/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Контрагент | `CounterpartyID` / `counterpartyId` | Ссылка → Контрагенты | — |
| Тип | `Type` / `type` | Перечисление `contract.ContractType` | — |
| Валюта | `CurrencyID` / `currencyId` | Ссылка → Валюты; допускает null в модели | — |
| Дата начала | `ValidFrom` / `validFrom` | Дата; допускает null в модели | — |
| Дата окончания | `ValidTo` / `validTo` | Дата; допускает null в модели | — |
| Срок оплаты (дн.) | `PaymentTermDays` / `paymentTermDays` | Целое число | — |
| Описание | `Description` / `description` | Строка; допускает null в модели | — |

### Блокчейн-сети — `blockchain_network`

Модель: `BlockchainNetwork`. Таблица: `cat_blockchain_networks`. Источник: [model.go](../configurations/crypto/domain/catalogs/blockchain_network/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Источник RPC (file/database) | `RPCConfigSource` / `rpcConfigSource` | Строка | — |
| Семейство сети | `ChainFamily` / `chainFamily` | Перечисление `crypto.ChainFamily` | — |
| Идентификатор сети | `NetworkIdentifier` / `networkIdentifier` | Строка | — |
| Нативный токен | `NativeTokenSymbol` / `nativeTokenSymbol` | Строка | — |
| Десятичные знаки | `NativeDecimals` / `nativeDecimals` | Целое число | — |
| Подтверждения | `ConfirmationsNeeded` / `confirmationsNeeded` | Целое число | — |
| Режим финальности | `FinalityMode` / `finalityMode` | Перечисление `crypto.FinalityMode` | — |
| Время блока (сек) | `BlockTimeSeconds` / `blockTimeSeconds` | Целое число | — |
| Explorer URL (шаблон) | `ExplorerURL` / `explorerUrl` | Строка | — |
| Активна | `IsActive` / `isActive` | Булево | — |

### Токены — `token`

Модель: `Token`. Таблица: `cat_tokens`. Источник: [model.go](../configurations/crypto/domain/catalogs/token/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Сеть | `NetworkID` / `networkId` | Ссылка → Блокчейн-сети | — |
| Адрес контракта | `ContractAddress` / `contractAddress` | Строка | — |
| Символ | `Symbol` / `symbol` | Строка | — |
| Десятичные знаки | `DecimalPlaces` / `decimalPlaces` | Целое число | — |
| Стандарт | `Standard` / `tokenStandard` | Перечисление `token.TokenStandard` | — |
| Активен | `IsActive` / `isActive` | Булево | — |
| Валюта | `CurrencyID` / `currencyId` | Ссылка → Валюты; допускает null в модели | — |
| Порог свипа | `SweepThreshold` / `sweepThreshold` | Криптосумма | — |
| Макс. возраст свипа (ч) | `SweepMaxAgeHours` / `sweepMaxAgeHours` | Целое число | — |
| Остаток после свипа | `SweepRetainAmount` / `sweepRetainAmount` | Криптосумма | — |

### Мерчанты — `merchant`

Модель: `Merchant`. Таблица: `cat_merchants`. Источник: [model.go](../configurations/crypto/domain/catalogs/merchant/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Юр. наименование | `LegalName` / `legalName` | Строка | — |
| Webhook URL | `WebhookURL` / `webhookUrl` | Строка | — |
| Активен | `IsActive` / `isActive` | Булево | — |
| Статус KYB | `KYBStatus` / `kybStatus` | Перечисление `merchant.KYBStatus` | — |

### Кошельки — `wallet`

Модель: `Wallet`. Таблица: `cat_wallets`. Источник: [model.go](../configurations/crypto/domain/catalogs/wallet/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Сеть | `NetworkID` / `networkId` | Ссылка → Блокчейн-сети | — |
| Мерчант назначения | `MerchantID` / `merchantId` | Ссылка → Мерчанты; допускает null в модели | Текущее назначение не заменяет custody owner |
| Владелец средств | `CustodyMerchantID` / `custodyMerchantId` | Ссылка → Мерчанты; допускает null в модели | Неизменяемый custody owner |
| Адрес выдан | `DepositAssignedAt` / `depositAssignedAt` | Дата и время; допускает null в модели | Persistent assignment |
| Адрес выведен из обращения | `DepositRetiredAt` / `depositRetiredAt` | Дата и время; допускает null в модели | Адрес сохраняется для наблюдения |
| AML display | `RiskDisplay` | `aml.WalletDisplay` | Вычисляемое внутреннее поле, JSON модели скрыт; DTO публикует разрешённую risk-проекцию |
| Адрес | `Address` / `address` | Строка | — |
| Нормализованный ключ адреса | `AddressKey` | Строка | Внутреннее поле; JSON скрыт |
| Деривация | `DerivationPath` / `derivationPath` | Строка | — |
| Vault Key ID | `VaultKeyID` / `vaultKeyId` | Строка | — |
| Уровень | `Tier` / `tier` | Перечисление `wallet.WalletTier` | — |
| Роль | `Role` / `walletRole` | Перечисление `wallet.WalletRole` | — |
| Статус | `Status` / `status` | Перечисление `wallet.WalletStatus` | — |
| Аренда до | `LeasedUntil` / `leasedUntil` | Дата и время; допускает null в модели | — |
| Арендован для | `LeasedForID` / `leasedForId` | Ссылка → Крипто-инвойс; допускает null в модели | — |
| Переиспользование после | `CooldownUntil` / `cooldownUntil` | Дата и время; допускает null в модели | — |
| Активен | `IsActive` / `isActive` | Булево | — |
| Режим аллокации | `AllocationMode` / `allocationMode` | Перечисление `wallet.AllocationMode` | — |
| ID клиента | `CustomerID` / `customerId` | Строка | — |
| Последний свип | `LastSweptAt` / `lastSweptAt` | Дата и время; допускает null в модели | — |
| Активация в сети | `ChainActivationStatus` / `chainActivationStatus` | Перечисление `wallet.ChainActivationStatus` | — |
| Аллокация заблокирована | `AllocationHeld` / `allocationHeld` | Булево | Вычисляемое поле или отдельное хранение |
| Причины блокировки аллокации | `AllocationHoldReasons` / `allocationHoldReasons` | Массив `string` | Вычисляемое поле или отдельное хранение |

### Аккаунты провайдеров ресурсов — `crypto_provider_account`

Модель: `CryptoProviderAccount`. Таблица: `cat_crypto_provider_accounts`. Источник: [model.go](../configurations/crypto/domain/catalogs/crypto_provider_account/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Провайдер | `Provider` / `provider` | Строка | — |
| Сеть | `NetworkID` / `networkId` | Ссылка → Блокчейн-сети | — |
| Токен баланса | `BalanceTokenID` / `balanceTokenId` | Ссылка → Токены | — |
| Внешний аккаунт | `ExternalAccountRef` / `externalAccountRef` | Строка | — |
| Зашифрованные реквизиты доступа | `CredentialsEnc` | Байты / JSON | Внутреннее поле; JSON скрыт |
| Версия реквизитов доступа | `CredentialsVersion` / `credentialsVersion` | Целое число | — |
| Дата изменения реквизитов доступа | `CredentialsUpdatedAt` / `credentialsUpdatedAt` | Дата и время; допускает null в модели | — |
| Активен | `IsActive` / `isActive` | Булево | — |

Секретные реквизиты доступа записываются через специальные DTO и хранятся в `credentials_enc`; расшифрованные значения не являются обычными читаемыми реквизитами справочника.

### Источники курсов — `rate_source`

Модель: `RateSource`. Таблица: `cat_rate_sources`. Источник: [model.go](../internal/domain/catalogs/rate_source/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Тип источника | `SourceType` / `sourceType` | Перечисление `rate_source.SourceType` | — |
| Пул аккаунтов | `IntegrationPoolID` / `integrationPoolId` | Ссылка → Пулы аккаунтов интеграций; допускает null в модели | — |
| Лимит запросов/мин | `RateLimitRPM` / `rateLimitRpm` | Целое число | — |
| Активен | `IsActive` / `isActive` | Булево | — |

### Аккаунты интеграций — `integration_account`

Модель: `Account`. Таблица: `cat_integration_accounts`. Источник: [model.go](../internal/domain/integrations/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Провайдер | `Provider` / `provider` | Перечисление `integrations.Provider` | — |
| Внешний аккаунт | `ExternalAccountRef` / `externalAccountRef` | Строка | Сопоставление при импорте и защита от дублей; рабочий выбор аккаунта выполняется по UUID |
| Активен | `IsActive` / `isActive` | Булево | — |
| День обновления квоты | `ResetDay` / `resetDay` | Целое число | — |
| Часовой пояс квоты | `ResetTimezone` / `resetTimezone` | Строка | — |
| Зашифрованные реквизиты доступа | `CredentialsEnc` | Байты / JSON | Внутреннее поле; JSON скрыт |
| Версия ключей | `CredentialsVersion` / `credentialsVersion` | Целое число | Только чтение |
| Дата изменения реквизитов доступа | `CredentialsUpdatedAt` / `credentialsUpdatedAt` | Дата и время; допускает null в модели | Только чтение |
| Срок действия ключей | `CredentialsExpiresAt` / `credentialsExpiresAt` | Дата и время; допускает null | Ручной срок credentials |
| Начало ручного периода | `ManualPeriodStartedAt` / `manualPeriodStartedAt` | Дата и время; допускает null | Только чтение |
| Версия ручного периода | `ManualPeriodVersion` / `manualPeriodVersion` | Целое число | Только чтение |
| Входящие credentials | `PendingCredentials` | Credentials | Временное write-only поле, `db:"-" json:"-"` |

Секретные реквизиты доступа записываются через специальные DTO и хранятся в `credentials_enc`; расшифрованные значения не являются обычными читаемыми реквизитами справочника.

### Пулы аккаунтов интеграций — `integration_pool`

Модель: `Pool`. Таблица: `cat_integration_pools`. Источник: [model.go](../internal/domain/integrations/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Провайдер | `Provider` / `provider` | Перечисление `integrations.Provider` | — |
| Активен | `IsActive` / `isActive` | Булево | — |
| Аккаунты пула | `AccountIDs` / `accountIds` | Массив `id.ID` | Вычисляемое поле или отдельное хранение |

`AccountIDs` — упорядоченный состав пула; хранится отдельно в `sys_integration_pool_accounts`, а не в строке `cat_integration_pools`.

### Подключения RPC — `crypto_rpc_endpoint`

Модель: `RPCEndpoint`. Таблица: `sys_crypto_rpc_endpoints`. Источник: [endpoint.go](../configurations/crypto/domain/crypto/rpcconfig/endpoint.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Сеть | `NetworkID` / `networkId` | Ссылка → Блокчейн-сети | — |
| Роль | `Role` / `role` | Строка | — |
| Код провайдера | `ProviderID` / `providerId` | Строка | — |
| Группа доверия | `TrustGroup` / `trustGroup` | Строка | — |
| Адрес RPC | `URL` / `url` | Строка | — |
| Пул аккаунтов | `PoolID` / `poolId` | Ссылка → Пулы аккаунтов интеграций; допускает null в модели | — |
| Имя ключа | `Slot` / `credentialSlot` | Строка | — |
| Приоритет | `Priority` / `priority` | Целое число | — |
| Минимальный интервал (мс) | `MinRequestIntervalMS` / `minRequestIntervalMs` | Целое число | — |
| Отключить keep-alive | `DisableKeepAlives` / `disableKeepAlives` | Булево | — |
| Активен | `IsActive` / `isActive` | Булево | — |

## Подчинённые справочники

Эти объекты принадлежат мерчанту, имеют отдельные API и таблицы, но не регистрируются конфигурацией как обычные справочники. Общие реквизиты `entity.Catalog` к ним автоматически не добавляются.

### API-ключи мерчантов

Таблица: `cat_merchant_api_keys`. Источник: [api_key.go](../configurations/crypto/domain/catalogs/merchant/api_key.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Ссылка | `ID` / `id` | UUID | — |
| Мерчант | `MerchantID` / `merchantId` | Ссылка → Мерчанты | — |
| Наименование | `Name` / `name` | Строка | — |
| Префикс ключа | `KeyPrefix` / `keyPrefix` | Строка | — |
| Хеш ключа | `KeyHash` | Строка | Внутреннее поле; JSON скрыт |
| Разрешённые операции | `Scopes` / `scopes` | Массив `APIKeyScope` | — |
| Активен | `IsActive` / `isActive` | Булево | — |
| Последнее использование | `LastUsedAt` / `lastUsedAt` | Дата и время; допускает null в модели | — |
| Срок действия | `ExpiresAt` / `expiresAt` | Дата и время; допускает null в модели | — |
| Создавший пользователь | `CreatedByUserID` / `createdByUserId` | Ссылка → Пользователи; допускает null в модели | — |
| Дата создания | `CreatedAt` / `createdAt` | Дата и время | — |
| Дата изменения | `UpdatedAt` / `updatedAt` | Дата и время | — |

### Webhook-подписки мерчантов

Таблица: `cat_merchant_webhook_endpoints`. Источник: [merchant_webhook_endpoint.go](../configurations/crypto/domain/crypto/merchant_webhook_endpoint.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Ссылка | `ID` / `id` | UUID | — |
| Мерчант | `MerchantID` | Ссылка → Мерчанты | Внутреннее поле; JSON скрыт |
| Наименование | `Name` / `name` | Строка | — |
| Адрес | `URL` / `url` | Строка | — |
| Типы событий | `EnabledEvents` / `enabledEvents` | Массив `WebhookEventType` | — |
| Основной | `IsDefault` / `isDefault` | Булево | — |
| Активен | `IsActive` / `isActive` | Булево | — |
| Ссылка на секрет | `SecretRef` | Строка | Внутреннее поле; JSON скрыт |
| Версия секрета | `SecretVersion` / `secretVersion` | Целое число | — |
| Предыдущая ссылка на секрет | `PreviousSecretRef` | Строка | Внутреннее поле; JSON скрыт |
| Предыдущая версия секрета | `PreviousSecretVersion` | Целое число; допускает null в модели | Внутреннее поле; JSON скрыт |
| Предыдущий секрет действует до | `PreviousSecretValidUntil` / `previousSecretValidUntil` | Дата и время; допускает null в модели | — |
| Версия | `Version` / `version` | Целое число | — |
| Дата создания | `CreatedAt` / `createdAt` | Дата и время | — |
| Дата изменения | `UpdatedAt` / `updatedAt` | Дата и время | — |

## Документы

### Крипто-инвойс — `crypto_invoice`

Модель: `CryptoInvoice`. Таблица: `doc_crypto_invoices`. Источник: [model.go](../configurations/crypto/domain/documents/crypto_invoice/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Публичная ссылка | `PublicRef` / `publicRef` | Строка | — |
| Мерчант | `MerchantID` / `merchantId` | Ссылка → Мерчанты | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Кошелёк | `WalletID` / `walletId` | Ссылка → Кошельки; допускает null в модели | — |
| Ожидаемая сумма | `ExpectedAmount` / `expectedAmount` | Криптосумма | — |
| Полученная сумма | `ReceivedAmount` / `receivedAmount` | Криптосумма | — |
| Подтвержденная сумма | `ConfirmedAmount` / `confirmedAmount` | Криптосумма | — |
| Зачисленная сумма | `CreditedAmount` / `creditedAmount` | Криптосумма | — |
| Сумма переплаты | `OverpaidAmount` / `overpaidAmount` | Криптосумма | — |
| Статус | `Status` / `status` | Перечисление `crypto_invoice.InvoiceStatus` | — |
| Один платёж на инвойс | `SinglePayment` / `singlePayment` | Булево | — |
| Выбранный платёж | `SelectedPaymentID` | Ссылка → Крипто-платёж; допускает null в модели | Внутреннее поле; JSON скрыт |
| Истекает | `ExpiresAt` / `expiresAt` | Дата и время | — |
| Notification URL | `NotificationURL` / `notificationUrl` | Строка | — |
| Return URL | `ReturnURL` / `returnUrl` | Строка | — |
| Метаданные | `Metadata` / `metadata` | Структура / JSON | — |
| Требуемые подтверждения | `RequiredConfirmations` / `requiredConfirmations` | Целое число | — |
| Режим финальности | `FinalityMode` / `finalityMode` | Строка | — |
| Оплачен | `PaidAt` / `paidAt` | Дата и время; допускает null в модели | — |
| Подтвержден | `ConfirmedAt` / `confirmedAt` | Дата и время; допускает null в модели | — |
| Завершен | `CompletedAt` / `completedAt` | Дата и время; допускает null в модели | — |
| Отозван | `ReversedAt` / `reversedAt` | Дата и время; допускает null в модели | — |
| Число просмотров | `ViewCount` | Целое число | Внутреннее поле; JSON скрыт |
| Первый просмотр | `FirstViewedAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Последний просмотр | `LastViewedAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Внешний ID | `ExternalID` / `externalId` | Строка | — |
| Номер заказа | `OrderID` / `orderId` | Строка | — |
| TTL | `TTLMinutes` / `ttlMinutes` | Целое число | — |
| ID клиента | `CustomerID` / `customerId` | Строка | — |
| Источник создания | `CreationSource` / `creationSource` | Перечисление `crypto_invoice.CreationSource` | — |
| Назначение инвойса | `InvoiceKind` | Перечисление `crypto_invoice.InvoiceKind` | Внутреннее поле; JSON скрыт |
| API-ключ | `APIKeyID` / `apiKeyId` | Ссылка → API-ключи мерчантов; допускает null в модели | — |

### Крипто-платёж — `crypto_payment`

Модель: `CryptoPayment`. Таблица: `doc_crypto_payments`. Источник: [model.go](../configurations/crypto/domain/documents/crypto_payment/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Инвойс | `InvoiceID` / `invoiceId` | Ссылка → Крипто-инвойс | — |
| Мерчант | `MerchantID` / `merchantId` | Ссылка → Мерчанты | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Кошелёк | `WalletID` / `walletId` | Ссылка → Кошельки | — |
| Сеть | `NetworkID` / `networkId` | Ссылка → Блокчейн-сети | — |
| TX Hash | `TxHash` / `txHash` | Строка | — |
| Индекс события | `EventIndex` / `eventIndex` | Целое число | — |
| Тип события | `EventKind` / `eventKind` | Строка | — |
| Доказательство перевода | `VerificationID` / `verificationId` | UUID; допускает null в модели | — |
| Отправитель | `FromAddress` / `fromAddress` | Строка | — |
| Отправитель транзакции | `SourceAddress` / `sourceAddress` | Строка | — |
| Nonce отправителя | `SourceNonce` / `sourceNonce` | Целое число; допускает null в модели | — |
| Замещающая транзакция | `ReplacementTxHash` / `replacementTxHash` | Строка | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |
| Блок | `BlockNumber` / `blockNumber` | Целое число | — |
| Хеш блока | `BlockHash` / `blockHash` | Строка | — |
| Финальность | `FinalityStatus` / `finalityStatus` | Строка | — |
| Каноничность | `Canonicality` / `canonicality` | Строка | — |
| Подтверждения | `Confirmations` / `confirmations` | Целое число | — |
| Требуемые подтверждения | `RequiredConfs` / `requiredConfs` | Целое число | — |
| Статус | `Status` / `status` | Перечисление `crypto_payment.PaymentStatus` | — |
| Комиссия фикс | `FeeFixed` / `feeFixed` | Криптосумма | — |
| Комиссия % | `FeePercentBP` / `feePercentBp` | Целое число | — |
| Мин. комиссия | `FeeMin` / `feeMin` | Криптосумма | — |
| Макс. комиссия | `FeeMax` / `feeMax` | Криптосумма | — |
| Обнаружен | `DetectedAt` / `detectedAt` | Дата и время | — |
| Подтверждён | `ConfirmedAt` / `confirmedAt` | Дата и время; допускает null в модели | — |
| Confirmation worker | `ConfirmationClaimedBy` | Строка | Внутреннее поле; JSON скрыт |
| Confirmation claim time | `ConfirmationClaimedAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Confirmation lease expiry | `ConfirmationLeaseExpiresAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Next confirmation check | `NextConfirmationCheckAt` | Дата и время | Внутреннее поле; JSON скрыт |
| Confirmation attempts | `ConfirmationCheckAttempts` | Целое число | Внутреннее поле; JSON скрыт |
| Last confirmation check | `LastConfirmationCheckedAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Следующая проверка каноничности | `NextCanonicalityCheckAt` | Дата и время | Внутреннее поле; JSON скрыт |
| Последняя проверка каноничности | `LastCanonicalityCheckedAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Попытки проверки каноничности | `CanonicalityCheckAttempts` | Целое число | Внутреннее поле; JSON скрыт |
| Последняя ошибка проверки каноничности | `CanonicalityLastError` | Строка | Внутреннее поле; JSON скрыт |

### Заявка на вывод — `withdrawal_request`

Модель: `WithdrawalRequest`. Таблица: `doc_withdrawal_requests`. Источник: [model.go](../configurations/crypto/domain/documents/withdrawal_request/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Мерчант | `MerchantID` / `merchantId` | Ссылка → Мерчанты | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |
| Адрес назначения | `DestAddress` / `destAddress` | Строка | — |
| Адрес из белого списка | `AddressID` / `addressId` | UUID | — |
| Статус | `Status` / `status` | Перечисление `withdrawal_request.Status` | — |
| Утвердил | `ApprovedBy` / `approvedBy` | Ссылка → Пользователи; допускает null в модели | — |
| Утверждено | `ApprovedAt` / `approvedAt` | Дата и время; допускает null в модели | — |
| Причина отклонения | `RejectionReason` / `rejectionReason` | Строка | — |
| Крипто-вывод | `WithdrawalID` / `withdrawalId` | Ссылка → Крипто-вывод; допускает null в модели | — |

Объект зарегистрирован через `RegisterCustomDocument`: создание, утверждение, отказ и подписание обслуживаются отдельным сценарием. При создании проведение уменьшает доступный баланс мерчанта; отказ или ошибка возвращают его компенсирующими движениями.

### Крипто-вывод — `crypto_withdrawal`

Модель: `CryptoWithdrawal`. Таблица: `doc_crypto_withdrawals`. Источник: [model.go](../configurations/crypto/domain/documents/crypto_withdrawal/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Мерчант | `MerchantID` / `merchantId` | Ссылка → Мерчанты | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Исходный кошелёк | `SourceWalletID` / `sourceWalletId` | Ссылка → Кошельки | — |
| Адрес назначения | `DestAddress` / `destAddress` | Строка | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |
| Комиссия сети | `NetworkFee` / `networkFee` | Криптосумма | — |
| Токен комиссии | `NetworkFeeTokenID` / `networkFeeTokenId` | Ссылка → Токены; допускает null в модели | — |
| TX Hash | `TxHash` / `txHash` | Строка | — |
| Статус | `Status` / `status` | Перечисление `crypto_withdrawal.WithdrawalStatus` | — |
| Статус учёта сетевого результата | `SettlementStatus` / `settlementStatus` | Перечисление `outbound_settlement.Status` | — |
| Дата проверки сетевого результата | `SettlementCheckedAt` / `settlementCheckedAt` | Дата и время; допускает null в модели | — |
| Ошибка учёта сетевого результата | `SettlementError` / `settlementError` | Строка | — |
| Обработчик сетевого результата | `SettlementClaimedBy` | Строка | Внутреннее поле; JSON скрыт |
| Начало обработки сетевого результата | `SettlementClaimedAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Срок блокировки обработки | `SettlementLeaseExpiresAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Результат сети | `ChainResult` / `chainResult` | Перечисление `outbound_settlement.ChainResult` | — |
| Использовано Energy | `EnergyUsed` / `energyUsed` | Целое число | — |
| Комиссия Bandwidth | `NetFee` / `netFee` | Криптосумма | — |
| Комиссия Energy | `EnergyFee` / `energyFee` | Криптосумма | — |
| Использовано Bandwidth | `NetUsage` / `netUsage` | Целое число | — |

### Крипто-свип — `crypto_sweep`

Модель: `CryptoSweep`. Таблица: `doc_crypto_sweeps`. Источник: [model.go](../configurations/crypto/domain/documents/crypto_sweep/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Hot Wallet | `HotWalletID` / `hotWalletId` | Ссылка → Кошельки | — |
| Итого | `TotalAmount` / `totalAmount` | Криптосумма | — |
| Комиссия | `TotalFee` / `totalFee` | Криптосумма | — |
| Статус | `Status` / `status` | Перечисление `crypto_sweep.SweepStatus` | — |

Broadcast сохраняет snapshot ресурсных расходов, без principal. `posted` не означает подтверждённый principal; он появляется отдельно при успешном final settlement каждой строки с independent indexed proof. Reverted строка содержит только фактический network fee, `confirmed=false`. Exact AML coverage использует physical movement IDs конкретной строки, без ожидания общего пакета. Generic repost/unpost и новое поколение закрыты.

#### Табличная коллекция «Кошельки» — `lines`

SQL-часть с ключом `lines` объявлена в `crypto_sweep.Definition.Parts`. Строки хранятся в `doc_crypto_sweeps__lines`.

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Идентификатор строки | `LineID` / `lineId` | UUID | — |
| № | `LineNo` / `lineNo` | Целое число | — |
| Кошелёк | `WalletID` / `walletId` | Ссылка → Кошельки | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |
| Комиссия | `NetworkFee` / `networkFee` | Криптосумма | — |
| TX Hash | `TxHash` / `txHash` | Строка | — |
| Подтверждён | `Confirmed` / `confirmed` | Булево | — |
| Токен сетевой комиссии | `NetworkFeeTokenID` / `networkFeeTokenId` | Ссылка → Токены; допускает null в модели | — |
| Статус учёта сетевого результата | `SettlementStatus` / `settlementStatus` | Перечисление `outbound_settlement.Status` | — |
| Дата проверки сетевого результата | `SettlementCheckedAt` / `settlementCheckedAt` | Дата и время; допускает null в модели | — |
| Ошибка учёта сетевого результата | `SettlementError` / `settlementError` | Строка | — |
| Обработчик сетевого результата | `SettlementClaimedBy` | Строка | Внутреннее поле; JSON скрыт |
| Начало обработки сетевого результата | `SettlementClaimedAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Срок блокировки обработки | `SettlementLeaseExpiresAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Результат сети | `ChainResult` / `chainResult` | Перечисление `outbound_settlement.ChainResult` | — |
| Использовано Energy | `EnergyUsed` / `energyUsed` | Целое число | — |
| Комиссия Bandwidth | `NetFee` / `netFee` | Криптосумма | — |
| Комиссия Energy | `EnergyFee` / `energyFee` | Криптосумма | — |
| Использовано Bandwidth | `NetUsage` / `netUsage` | Целое число | — |

#### Табличная коллекция «Расходы платформы» — `platformCostLines`

Коллекция объявлена в `crypto_sweep.Definition.DerivedParts`: она заполняется при проведении и не имеет SQL-таблицы.

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Сеть | `NetworkID` / `networkId` | Ссылка → Блокчейн-сети | — |
| Токен расхода | `CostTokenID` / `costTokenId` | Ссылка → Токены | — |
| Вид расхода | `CostType` / `costType` | Перечисление `crypto_platform_cost.PlatformCostType` | — |
| Провайдер | `Provider` / `provider` | Строка | — |
| Внешний заказ | `ExternalOrderID` / `externalOrderId` | Строка | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |

### Казначейский вывод — `treasury_withdrawal`

Модель: `TreasuryWithdrawal`. Таблица: `doc_treasury_withdrawals`. Источник: [model.go](../configurations/crypto/domain/documents/treasury_withdrawal/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Исходный кошелёк | `SourceWalletID` / `sourceWalletId` | Ссылка → Кошельки | — |
| Адрес назначения | `DestAddress` / `destAddress` | Строка | — |
| Адрес назначения | `AddressID` / `addressId` | UUID | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |
| Комиссия сети | `NetworkFee` / `networkFee` | Криптосумма | — |
| Токен комиссии | `NetworkFeeTokenID` / `networkFeeTokenId` | Ссылка → Токены; допускает null в модели | — |
| TX Hash | `TxHash` / `txHash` | Строка | — |
| Статус | `Status` / `status` | Перечисление `treasury_withdrawal.Status` | — |
| Утвердил | `ApprovedBy` / `approvedBy` | Ссылка → Пользователи; допускает null в модели | — |
| Утверждено | `ApprovedAt` / `approvedAt` | Дата и время; допускает null в модели | — |
| Причина отказа | `RejectionReason` / `rejectionReason` | Строка | — |
| Причина удержания | `HeldReason` / `heldReason` | Строка | — |
| Статус учёта сетевого результата | `SettlementStatus` / `settlementStatus` | Перечисление `outbound_settlement.Status` | — |
| Дата проверки сетевого результата | `SettlementCheckedAt` / `settlementCheckedAt` | Дата и время; допускает null в модели | — |
| Ошибка учёта сетевого результата | `SettlementError` / `settlementError` | Строка | — |
| Обработчик сетевого результата | `SettlementClaimedBy` | Строка | Внутреннее поле; JSON скрыт |
| Начало обработки сетевого результата | `SettlementClaimedAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Срок блокировки обработки | `SettlementLeaseExpiresAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Результат сети | `ChainResult` / `chainResult` | Перечисление `outbound_settlement.ChainResult` | — |
| Использовано Energy | `EnergyUsed` / `energyUsed` | Целое число | — |
| Комиссия Bandwidth | `NetFee` / `netFee` | Криптосумма | — |
| Комиссия Energy | `EnergyFee` / `energyFee` | Криптосумма | — |
| Использовано Bandwidth | `NetUsage` / `netUsage` | Целое число | — |

Broadcast не создаёт physical principal или expense platform revenue. Wallet/revenue reservations сохраняются active до final outcome. Successful settlement атомарно проводит principal, точные fee partitions, actual network fee/cost и consume резервов; revert записывает только actual network fee и освобождает principal/revenue. `posted` на broadcast означает snapshot состояния.

#### Табличная коллекция «Источники комиссии» — `feeLines`

Коллекция объявлена в `treasury_withdrawal.Definition.DerivedParts`: она загружается из резервов комиссии и не имеет SQL-таблицы.

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Мерчант | `MerchantID` / `merchantId` | Ссылка → Мерчанты | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Вид комиссии | `FeeType` / `feeType` | Перечисление `crypto_fee.FeeType` | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |

### Сетевая криптооперация — `crypto_network_operation`

Модель: `CryptoNetworkOperation`. Таблица: `doc_crypto_network_operations`. Источник: [model.go](../configurations/crypto/domain/documents/crypto_network_operation/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Операция | `OperationType` / `operationType` | Перечисление `crypto_network_operation.OperationType` | — |
| Статус | `Status` / `status` | Перечисление `crypto_network_operation.Status` | — |
| Сеть | `NetworkID` / `networkId` | Ссылка → Блокчейн-сети | — |
| Целевой кошелёк | `TargetWalletID` / `targetWalletId` | Ссылка → Кошельки | — |
| Адрес назначения | `TargetAddress` / `targetAddress` | Строка | — |
| Кошелёк списания | `SourceWalletID` / `sourceWalletId` | Ссылка → Кошельки | — |
| Токен расхода | `CostTokenID` / `costTokenId` | Ссылка → Токены | — |
| Сумма расхода | `CostAmount` / `costAmount` | Криптосумма | — |
| Хеш транзакции | `TxHash` / `txHash` | Строка | — |
| Сетевой расчёт | `ChainSettlementID` / `chainSettlementId` | UUID; допускает null в модели | — |
| Дата финальности | `FinalizedAt` / `finalizedAt` | Дата и время; допускает null в модели | — |

### Аренда TRON-ресурсов — `crypto_resource_rental`

Модель: `CryptoResourceRental`. Таблица: `doc_crypto_resource_rentals`. Источник: [model.go](../configurations/crypto/domain/documents/crypto_resource_rental/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Аккаунт провайдера | `ProviderAccountID` / `providerAccountId` | Ссылка → Аккаунты провайдеров ресурсов | — |
| Сеть | `NetworkID` / `networkId` | Ссылка → Блокчейн-сети | — |
| Кошелёк | `ReceiveWalletID` / `receiveWalletId` | Ссылка → Кошельки | — |
| Токен расхода | `CostTokenID` / `costTokenId` | Ссылка → Токены | — |
| Ресурс | `ResourceType` / `resourceType` | Строка | — |
| Режим | `RentalMode` / `rentalMode` | Строка | — |
| Период | `RentalPeriod` / `rentalPeriod` | Строка | — |
| Запрошено | `RequestedAmount` / `requestedAmount` | Целое число | — |
| Делегировано | `DelegatedAmount` / `delegatedAmount` | Целое число | — |
| Зарезервировано | `ReservedAmount` / `reservedAmount` | Целое число | — |
| Потреблено | `ConsumedAmount` / `consumedAmount` | Целое число | — |
| Стоимость | `GrossCostAmount` / `grossCostAmount` | Криптосумма | — |
| Возврат | `RefundAmount` / `refundAmount` | Криптосумма | — |
| Чистая стоимость | `NetCostAmount` / `netCostAmount` | Криптосумма | — |
| Распределено | `AllocatedCostAmount` / `allocatedCostAmount` | Криптосумма | — |
| Не использовано | `UnusedCostAmount` / `unusedCostAmount` | Криптосумма | — |
| Провайдер | `Provider` / `provider` | Строка | — |
| Внешний ключ | `OutTradeNo` / `outTradeNo` | Строка | — |
| Заказ провайдера | `ExternalSerial` / `externalSerial` | Строка | — |
| Статус | `Status` / `status` | Перечисление `crypto_resource_rental.Status` | — |
| Учет стоимости | `CostStatus` / `costStatus` | Перечисление `crypto_resource_rental.CostStatus` | — |
| Баланс после | `ProviderBalanceAfter` / `providerBalanceAfter` | Криптосумма; допускает null в модели | — |
| Запрос провайдеру | `RequestJSON` | Байты / JSON | Внутреннее поле; JSON скрыт |
| Ответ провайдера | `ResponseJSON` | Байты / JSON | Внутреннее поле; JSON скрыт |
| Ошибка | `ErrorMessage` / `errorMessage` | Строка | — |
| Дата делегирования | `DelegatedAt` / `delegatedAt` | Дата и время; допускает null в модели | — |
| Дата активации | `ActivatedAt` / `activatedAt` | Дата и время; допускает null в модели | — |
| Дата запроса возврата ресурса | `ReclaimRequestedAt` / `reclaimRequestedAt` | Дата и время; допускает null в модели | — |
| Срок действия | `ExpiresAt` / `expiresAt` | Дата и время; допускает null в модели | — |
| Дата закрытия | `ClosedAt` / `closedAt` | Дата и время; допускает null в модели | — |
| Обработчик | `ClaimedBy` | Строка | Внутреннее поле; JSON скрыт |
| Начало обработки | `ClaimedAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |
| Срок блокировки обработки | `LeaseExpiresAt` | Дата и время; допускает null в модели | Внутреннее поле; JSON скрыт |

### Операция баланса провайдера — `crypto_provider_balance_operation`

Модель: `CryptoProviderBalanceOperation`. Таблица: `doc_crypto_provider_balance_operations`. Источник: [model.go](../configurations/crypto/domain/documents/crypto_provider_balance_operation/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Аккаунт провайдера | `ProviderAccountID` / `providerAccountId` | Ссылка → Аккаунты провайдеров ресурсов | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Наблюдение баланса | `ProviderObservationID` / `providerObservationId` | UUID; допускает null в модели | — |
| Кошелёк-источник | `SourceWalletID` / `sourceWalletId` | Ссылка → Кошельки; допускает null в модели | — |
| Операция | `OperationType` / `operationType` | Строка | — |
| Направление | `RecordType` / `recordType` | Перечисление `entity.RecordType` | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |
| TX Hash | `TxHash` / `txHash` | Строка | — |
| Внешнее основание | `ExternalRef` / `externalRef` | Строка | — |
| Подтверждающие данные | `Evidence` | Байты / JSON | Внутреннее поле; JSON скрыт |
| Статус | `Status` / `status` | Строка | — |
| Утвердил | `ApprovedBy` / `approvedBy` | Ссылка → Пользователи; допускает null в модели | — |
| Дата одобрения | `ApprovedAt` / `approvedAt` | Дата и время; допускает null в модели | — |
| Причина одобрения | `ApprovalReason` / `approvalReason` | Строка | — |
| Отклонил | `RejectedBy` / `rejectedBy` | Ссылка → Пользователи; допускает null в модели | — |
| Дата отклонения | `RejectedAt` / `rejectedAt` | Дата и время; допускает null в модели | — |
| Причина отклонения | `RejectionReason` / `rejectionReason` | Строка | — |
| Режим решения | `DecisionMode` / `decisionMode` | Перечисление `crypto_provider_balance_operation.DecisionMode` | — |
| Версия политики решения | `DecisionPolicyVersion` / `decisionPolicyVersion` | Целое число | — |

## Документы отдельных сценариев

Следующие объекты хранятся в таблицах `doc_*`, но не зарегистрированы как стандартные документы в общем реестре. Их реквизиты описываются собственными моделями и SQL; использование базовых реквизитов `entity.Document` указано для каждого соответствующего объекта.

### Физическое криптопоступление — `crypto_custody_receipt`

Модель: `CryptoCustodyReceipt`, включает `entity.Document`. Таблица: `doc_crypto_custody_receipts`. Источники: [модель](../configurations/crypto/domain/documents/crypto_custody_receipt/model.go), [intake service](../configurations/crypto/application/cryptoapp/receipt_intake_service.go), [миграция 00004](../db/configuration/crypto/00004_crypto_custody.sql).

| Реквизит | Поле модели / JSON | Тип / назначение |
|---|---|---|
| Сеть, кошелёк, актив | `NetworkID` / `networkId`, `WalletID` / `walletId`, `TokenID` / `tokenId` | UUID-ссылки, связанные с proof |
| Владелец custody | `CustodyMerchantID` / `custodyMerchantId` | Неизменяемый snapshot; при отсутствии мерчанта поле опущено |
| Доказательство | `VerificationID` / `verificationId` | Persisted transfer verification; совпадает с document basis |
| Включение в блок | `OccurrenceID` / `occurrenceId` | Accounting occurrence |
| Признание principal | `PostingID` / `postingId` | Posting owner одного logical effect |
| Полная сумма | `Amount` / `amount` | RawAmount, целые minor units |
| Строки регистров | `CustodyLineID` / `custodyLineId`, `SuspenseLineID` / `suspenseLineId` | Стабильные UUID физических и suspense movements |
| Причина | `ReasonCode` / `reasonCode` | Закрытый набор reason codes |

Документ создаётся и проводится внутренним сервисом в одном коммите с recognition, audit и outbox. Он не зарегистрирован в публичном API/UI или automatic watcher. Требуется отключённая сеть без незавершённых отправок; после receipt её включение и legacy movements по этому wallet/token блокируются до будущего cutover. Merchant/fee movements, modify/repost/unpost запрещены. Reason codes: `no_allocation`, `wrong_token`, `timestamp_before_lease`, `retired_deposit_address`, `additional_single_payment`, `dust`, `treasury_unidentified`, `matched_receipt`. Код причины не распределяет средства и не задаёт AML-риск.

### Учётная криптокорректировка — `crypto_adjustment`

Модель: `FinancialAdjustment`. Таблица: `doc_crypto_adjustments`. Источники: [domain-модель](../configurations/crypto/domain/crypto/financial_adjustment.go), [application service](../configurations/crypto/application/cryptoapp/financial_adjustment_service.go).

Документ хранит immutable `basis_kind` (`payment_attribution` для режима `payment_reversal`, `wallet_variance` для `wallet_balance`) и внутренний `proposal_txid` для замораживания sources. API возвращает `basisKind`. Basis выводится из режима и источника, не из пользовательского evidence/tx hash. Проведённая корректировка требует exact financial set и `financial_correction_posted` outbox; chain effect она не занимает.

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Ссылка | `ID` / `id` | UUID | — |
| Крипто-платёж | `PaymentID` / `paymentId` | Ссылка → Крипто-платёж | — |
| Версия проведения | `PostedVersion` / `postedVersion` | Целое число | — |
| Режим корректировки | `Mode` / `mode` | Строка | — |
| Кошелёк | `WalletID` / `walletId` | Ссылка → Кошельки; допускает null в модели | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены; допускает null в модели | — |
| Направление | `Direction` / `direction` | Строка | — |
| Сумма | `Amount` / `amount` | Строка | — |
| Режим согласования | `DecisionMode` / `decisionMode` | Строка | — |
| Код причины | `ReasonCode` / `reasonCode` | Строка | — |
| Подтверждающие данные | `Evidence` / `evidence` | JSON | — |
| Инициатор | `MakerID` / `makerId` | Ссылка → Пользователи | — |
| Согласующий | `CheckerID` / `checkerId` | Ссылка → Пользователи; допускает null в модели | — |
| Статус | `Status` / `status` | Строка | — |
| Причина решения | `DecisionReason` / `decisionReason` | Строка | — |
| Дата создания | `CreatedAt` / `createdAt` | Дата и время | — |
| Дата решения | `DecidedAt` / `decidedAt` | Дата и время; допускает null в модели | — |

Режимы: `payment_reversal` — полное или частичное сторно движений платежа; `wallet_balance` — корректировка остатка кошелька. Согласование: `two_person` или `direct`. Статусы: `pending_approval`, `posted`, `rejected`. В режиме `wallet_balance` поля `payment_id` и `posted_version` в БД пусты; модель чтения подставляет нулевые значения.

Выбранные исходные движения хранятся в `reg_crypto_adjustment_sources`: `adjustment_id`, `source_register`, `source_line_id`, `amount`. Расширенная модель строки для просмотра:

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Регистр | `Register` / `register` | Строка | — |
| Идентификатор строки | `LineID` / `lineId` | UUID | — |
| Сумма | `Amount` / `amount` | Строка | — |
| Уже сторнировано | `Reversed` / `reversed` | Строка | — |
| Доступно для сторно | `Available` / `available` | Строка | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Измерение | `Dimension` / `dimension` | Строка | — |

### Корректировка хранения — `crypto_custody_adjustment`

Модель: `CryptoCustodyAdjustment`. Таблица: `doc_crypto_custody_adjustments`. Источник: [external_outflow.go](../configurations/crypto/domain/crypto/external_outflow.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Ссылка | `ID` | UUID | — |
| Внешняя исходящая операция | `ExternalOutflowID` | UUID | — |
| Сеть | `NetworkID` | Ссылка → Блокчейн-сети | — |
| Кошелёк | `WalletID` | Ссылка → Кошельки | — |
| Токен | `TokenID` | Ссылка → Токены | — |
| Сумма | `Amount` | Криптосумма | — |
| Статус | `Status` | Строка | — |
| Инициатор | `MakerID` | Ссылка → Пользователи | — |
| Принявший решение | `DecisionBy` | Ссылка → Пользователи; допускает null в модели | — |
| Причина решения | `DecisionReason` | Строка | — |
| Версия проведения | `PostedVersion` | Целое число | — |
| Дата создания | `CreatedAt` | Дата и время | — |
| Дата решения | `DecidedAt` | Дата и время; допускает null в модели | — |

### Пополнение сетевой комиссии — `crypto_native_funding`

Модель: `NativeFunding`. Таблица: `doc_crypto_native_fundings`. Источник: [native_funding.go](../configurations/crypto/domain/crypto/native_funding.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Ссылка | `ID` | UUID | — |
| Основание | `BasisID` | UUID | — |
| Сеть | `NetworkID` | Ссылка → Блокчейн-сети | — |
| Нативный токен | `NativeTokenID` | Ссылка → Токены | — |
| Кошелёк-источник | `SourceWalletID` | Ссылка → Кошельки | — |
| Кошелёк-получатель | `DestinationWalletID` | Ссылка → Кошельки | — |
| Тип основания | `BasisType` | Строка | — |
| Номер попытки | `Attempt` | Целое число | — |
| Сумма | `Amount` | Криптосумма | — |
| Резерв комиссии | `FeeReservationID` | UUID; допускает null в модели | — |
| Разрешение на подпись | `SigningAuthorizationID` | UUID; допускает null в модели | — |
| Отпечаток неподписанной транзакции | `UnsignedFingerprint` | Строка | — |
| Хеш транзакции | `TxHash` | Строка | — |
| Статус | `Status` | Строка | — |
| Последняя ошибка | `LastError` | Строка | — |

Модель содержит рабочие реквизиты перевода. Служебные поля хранения и состояния определены также в [миграции 00001](../db/configuration/crypto/00001_crypto_core.sql).

### Платёжная ссылка — `payment_link`

Таблица: `doc_payment_links`. Многоразовый шаблон, создающий крипто-инвойс при обращении по публичной ссылке. Полная структура хранения определена в [миграции 00001](../db/configuration/crypto/00001_crypto_core.sql); рабочая проекция — `RedeemablePaymentLink` в [checkout_page_service.go](../configurations/crypto/application/cryptoapp/checkout_page_service.go).

| Группа | Реквизиты |
|---|---|
| Идентификация | `id` — UUID; `public_ref` — публичный идентификатор; `deletion_mark` — пометка удаления; `version` — версия |
| Получатель и сумма | `merchant_id` → Мерчанты; `token_id` → Токены; `amount` — криптосумма; `description` — строка |
| Использование | `reusable` — булево; `max_uses`, `current_uses` — целые; `status` — `active` / `disabled`; `ttl_minutes` — срок инвойса в минутах |
| Аудит | `created_by`, `created_at`, `updated_at` |

## Регистры накопления

Измерения задают разрез учёта, ресурс хранит сумму, реквизиты дополняют движение. Платформа предоставляет общие типы `MovementBase` и `RecordType` в [register.go](../internal/core/entity/register.go). Прикладные регистры принадлежат конфигурациям. Типы движений криптовых регистров лежат рядом с регистрами в файлах `movement.go`. [Пакеты регистров крипто](../configurations/crypto/domain/registers/)

| Регистр | Измерения | Ресурс | Дополнительные реквизиты | Таблицы |
|---|---|---|---|---|
| Криптоостатки кошельков | Кошелёк, токен | Сумма (`RawAmount`) | Общие реквизиты движения | `reg_crypto_balance_movements`, `reg_crypto_balance_balances` |
| Крипторасчёты с мерчантами | Мерчант, токен | Сумма (`RawAmount`) | Общие реквизиты движения | `reg_crypto_merchant_balance_movements`, `reg_crypto_merchant_balance_balances` |
| Криптокомиссии | Мерчант, токен, вид комиссии | Сумма (`RawAmount`) | Общие реквизиты движения | `reg_crypto_fee_movements`, `reg_crypto_fee_balances` |
| Расходы платформы | Сеть, токен операции, токен расхода, вид расхода, назначение, провайдер | Сумма (`RawAmount`) | Внешний заказ | `reg_crypto_platform_cost_movements` |
| Балансы провайдеров | Аккаунт провайдера, токен | Сумма (`RawAmount`) | Операция, внешнее основание | `reg_crypto_provider_balance_movements` |
| Излишки и недостачи кошельков | Кошелёк, токен, вид расхождения (`surplus` / `shortage`) | Сумма `NUMERIC(78,0)` | Корректировка, период, идентификатор строки | `reg_crypto_wallet_variance_movements` |

Регистр излишков и недостач кошельков имеет собственную SQL-структуру без встраивания `MovementBase`. [Миграция 00001](../db/configuration/crypto/00001_crypto_core.sql)

### Общие реквизиты движения — `MovementBase`

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Идентификатор строки | `LineID` / `lineId` | UUID | — |
| Регистратор | `RecorderID` / `recorderId` | UUID | — |
| Тип регистратора | `RecorderType` / `recorderType` | Строка | — |
| Версия регистратора | `RecorderVersion` / `recorderVersion` | Целое число | — |
| Период | `Period` / `period` | Дата и время | — |
| Вид движения | `RecordType` / `recordType` | Перечисление `entity.RecordType` | — |
| Дата создания | `CreatedAt` / `createdAt` | Дата и время | — |

В финансовых SQL-регистрах есть дополнительные поля, отсутствующие в базовой Go-модели, в том числе `reversal_of_line_id` у криптоостатков, расчётов с мерчантами и комиссий. Изменение финансового результата выполняется новыми компенсирующими движениями; правила неизменности и частичного сторно заданы миграциями [00001](../db/configuration/crypto/00001_crypto_core.sql) и [00001](../db/configuration/crypto/00001_crypto_core.sql).

### Реквизиты конкретных движений

#### `CryptoBalanceMovement`

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Кошелёк | `WalletID` / `walletId` | Ссылка → Кошельки | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |

#### `CryptoMerchantBalanceMovement`

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Мерчант | `MerchantID` / `merchantId` | Ссылка → Мерчанты | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |

#### `CryptoFeeMovement`

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Мерчант | `MerchantID` / `merchantId` | Ссылка → Мерчанты | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Вид комиссии | `FeeType` / `feeType` | Перечисление `crypto_fee.FeeType` | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |

#### `CryptoPlatformCostMovement`

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Сеть | `NetworkID` / `networkId` | Ссылка → Блокчейн-сети | — |
| Токен операции | `OperationTokenID` / `operationTokenId` | Ссылка → Токены; допускает null в модели | — |
| Токен расхода | `CostTokenID` / `costTokenId` | Ссылка → Токены | — |
| Вид расхода | `CostType` / `costType` | Перечисление `crypto_platform_cost.PlatformCostType` | — |
| Назначение расхода | `Purpose` / `purpose` | Перечисление `crypto_platform_cost.PlatformCostPurpose` | — |
| Провайдер | `Provider` / `provider` | Строка | — |
| Внешний заказ | `ExternalOrderID` / `externalOrderId` | Строка | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |

#### `CryptoProviderBalanceMovement`

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Аккаунт провайдера | `ProviderAccountID` / `providerAccountId` | Ссылка → Аккаунты провайдеров ресурсов | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Вид операции | `OperationType` / `operationType` | Строка | — |
| Внешнее основание | `ExternalRef` / `externalRef` | Строка | — |
| Сумма | `Amount` / `amount` | Криптосумма | — |

### Основные документы-регистраторы

| Документ | Регистры, предусмотренные моделью проведения |
|---|---|
| Крипто-инвойс | Финансовые движения не формирует |
| Крипто-платёж | Криптоостатки кошельков; крипторасчёты с мерчантами; криптокомиссии |
| Заявка на вывод | Крипторасчёты с мерчантами |
| Крипто-вывод | Криптоостатки кошельков; криптокомиссии |
| Крипто-свип | Криптоостатки кошельков; расходы платформы |
| Казначейский вывод | Криптоостатки кошельков; криптокомиссии |
| Сетевая криптооперация | Криптоостатки кошельков; расходы платформы |
| Аренда TRON-ресурсов | Балансы провайдеров; расходы платформы |
| Операция баланса провайдера | Балансы провайдеров; криптоостатки кошельков, если предусмотрено операцией |

Конкретное движение зависит от состояния документа и операции; наличие источника движений не означает запись во все перечисленные регистры при каждом сохранении. Дополнительный учёт сетевых комиссий и корректировок выполняют специализированные сервисы.

## Регистры сведений

Термин «регистр сведений» здесь описывает назначение данных. Многие таблицы `reg_*` обслуживаются специализированными API и не публикуются отдельным объектом `/api/v1/meta`. В метаданных как объекты типа `register` описаны «Курсы валют» (`exchange_rate`) и все регистры, объявленные через `information.New` ([кто их читает](systems/auth-security.md#регистры-сведений)). У каждого из них, как и у регистра накопления, есть [экран записей](systems/posting-engine.md#просмотр-и-правка-записей).

### Курсы валют

Таблица: `reg_exchange_rates`. Разрез: валюта, базовая валюта, источник; история неизменяемых котировок включает время провайдера и версии. Формула: `Multiplier × Currency = Rate × BaseCurrency`. Источник: [model.go](../internal/domain/registers/exchange_rate/model.go), [миграция 00004](../db/migrations/00004_platform.sql).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Ссылка | `ID` / `id` | UUID | — |
| Валюта | `Currency` / `currency` | Структура `CurrencyRef` | — |
| Базовая валюта | `BaseCurrency` / `baseCurrency` | Структура `CurrencyRef` | — |
| Источник | `Source` / `source` | Структура `SourceRef` | — |
| Курс | `Rate` / `rate` | Десятичное число | — |
| Кратность | `Multiplier` / `multiplier` | Целое число | — |
| Дата котировки у провайдера | `ProviderUpdatedAt` / `providerUpdatedAt` | Дата и время | — |
| Дата получения | `ReceivedAt` / `receivedAt` | Дата и время | — |
| Дата записи | `RecordedAt` / `recordedAt` | Дата и время | — |
| Версия | `Version` / `version` | Целое число | — |
| Версия соответствия валюты | `MappingVersion` / `mappingVersion` | Целое число | — |
| Попытка загрузки | `FeedAttemptID` / `feedAttemptId` | UUID | — |

В модели чтения `Currency`, `BaseCurrency`, `Source` — вложенные представления ссылок с названием и кодом; в БД им соответствуют `currency_id`, `base_currency_id`, `rate_source_id`. Метаданные, политики полей и правила чтения описывает плоская запись `Record`: в ней эти поля называются `currencyId`, `baseCurrencyId` и `rateSourceId`.

### Соответствия валют источникам

Таблица: `reg_rate_source_mappings`. Составной ключ: валюта, базовая валюта, источник. Источник: [model.go](../internal/domain/registers/exchange_rate/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Валюта | `Currency` / `currency` | Структура `CurrencyRef` | — |
| Базовая валюта | `BaseCurrency` / `baseCurrency` | Структура `CurrencyRef` | — |
| Источник курсов | `SourceID` / `sourceId` | UUID | — |
| Внешний идентификатор | `ExternalID` / `externalId` | Строка | — |
| Активен | `IsActive` / `isActive` | Булево | — |
| Версия | `Version` / `version` | Целое число | — |

### Настройки свипа по мерчанту и токену

Таблица: `reg_merchant_token_config`. Измерения: мерчант, токен. Пустое значение настройки означает отсутствие индивидуального переопределения. Источник: [sweep_config.go](../configurations/crypto/domain/crypto/sweep_config.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Мерчант | `MerchantID` / `merchantId` | Ссылка → Мерчанты | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Порог свипа | `SweepThreshold` / `sweepThreshold` | Криптосумма; допускает null в модели | — |
| Максимальный возраст свипа, ч | `SweepMaxAgeHours` / `sweepMaxAgeHours` | Целое число; допускает null в модели | — |
| Остаток после свипа | `SweepRetainAmount` / `sweepRetainAmount` | Криптосумма; допускает null в модели | — |

### Тарифы комиссий

Таблица: `reg_fee_schedule`. Измерения: мерчант, токен, направление операции. Пустой мерчант задаёт общий тариф. `PercentBP`: 100 базисных пунктов = 1%. Источник: [fee_config.go](../configurations/crypto/domain/crypto/fee_config.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Мерчант | `MerchantID` / `merchantId` | Ссылка → Мерчанты; допускает null в модели | — |
| Токен | `TokenID` / `tokenId` | Ссылка → Токены | — |
| Направление | `Direction` / `direction` | Перечисление `crypto.FeeDirection` | — |
| Фиксированная комиссия | `FixedFee` / `fixedFee` | Криптосумма | — |
| Процент комиссии в базисных пунктах | `PercentBP` / `percentBp` | Целое число | — |
| Минимальная комиссия | `MinFee` / `minFee` | Криптосумма | — |
| Максимальная комиссия | `MaxFee` / `maxFee` | Криптосумма | — |
| Дата изменения | `UpdatedAt` / `updatedAt` | Дата и время | — |

### Остальные прикладные и технические регистры

Ниже приведены основные ключи и данные; полный состав технических колонок находится в миграциях и моделях подсистем.

| Объект | Основные ключи / данные | Хранение / источник |
|---|---|---|
| Разрешённые адреса выводов мерчанта | Мерчант, сеть, адрес, наименование, разрешение использования | `reg_withdrawal_addresses`; [00002](../db/configuration/crypto/00002_crypto_outbound.sql) |
| Адреса казначейских выводов | Сеть, адрес, наименование, активность, автор | `reg_treasury_withdrawal_addresses`; [00002](../db/configuration/crypto/00002_crypto_outbound.sql) |
| Состав пула интеграций | Пул, аккаунт, позиция | `sys_integration_pool_accounts`; [00004](../db/migrations/00004_platform.sql) |
| Состояние интеграций | Аккаунт / пул, квоты, состояние выбора | `sys_integration_account_state`, `sys_integration_pool_state`; [00004](../db/migrations/00004_platform.sql) |
| Политики сетей | Сеть, лимиты комиссии, пополнение комиссии, внешние ресурсы, повторы, блокировка, версия | `sys_crypto_network_policies`, `sys_crypto_external_resource_policies`; [network_policy.go](../configurations/crypto/domain/crypto/network_policy.go) |
| Политики пулов кошельков | Сеть, целевой размер пула, условия активации и выдачи | `sys_crypto_wallet_pool_policies`; [wallet_pool.go](../configurations/crypto/domain/crypto/wallet_pool.go) |
| Индивидуальные условия выдачи кошельков | Мерчант, сеть, переопределения лимитов | `reg_merchant_wallet_allocation_overrides`; [wallet_pool.go](../configurations/crypto/domain/crypto/wallet_pool.go) |
| Выдача адресов | Кошелёк, мерчант, инвойс / клиент, сроки и причина закрытия | `reg_crypto_wallet_allocations`; [wallet_allocation.go](../configurations/crypto/domain/crypto/wallet_allocation.go) |
| Входящие события и доказательства переводов | Сеть, транзакция, событие, блок, проверка, результат сопоставления | `reg_crypto_inbound_chain_events`, `reg_crypto_chain_observations`, `reg_crypto_transfer_verifications`; [00001](../db/configuration/crypto/00001_crypto_core.sql), [00001](../db/configuration/crypto/00001_crypto_core.sql) |
| Активации и ресурсы | Кошелёк, операция, заказ аренды, выделенные ресурсы, состояние | `reg_crypto_account_activations`, `reg_crypto_resource_allocations`, `reg_crypto_resource_allocation_events`; [00002](../db/configuration/crypto/00002_crypto_outbound.sql), [00002](../db/configuration/crypto/00002_crypto_outbound.sql) |
| Резервы | Документ-основание, кошелёк / токен, сумма, статус, срок | `reg_crypto_balance_reservations`, `reg_crypto_revenue_reservations`, `reg_crypto_fee_reservations`; [00002](../db/configuration/crypto/00002_crypto_outbound.sql), [00002](../db/configuration/crypto/00002_crypto_outbound.sql), [00001](../db/configuration/crypto/00001_crypto_core.sql) |
| Согласования и подпись | Намерение перевода, решение, подписант, авторизация, задание подписи | `reg_money_movement_intents`, `reg_money_movement_approvals`, `reg_money_movement_signing_jobs`, `reg_crypto_signing_authorizations`; [00002](../db/configuration/crypto/00002_crypto_outbound.sql), [00002](../db/configuration/crypto/00002_crypto_outbound.sql), [00002](../db/configuration/crypto/00002_crypto_outbound.sql) |
| Сетевые расчёты | Транзакция, итог исполнения, компоненты комиссии | `reg_crypto_chain_settlements`, `reg_crypto_chain_settlement_components`; [00001](../db/configuration/crypto/00001_crypto_core.sql) |
| Сверка и инциденты | Запуск сверки, кошелёк / токен, наблюдение, расхождение, блокировка | `reg_crypto_reconciliation_runs`, `reg_crypto_reconciliation_items`, `reg_crypto_reconciliation_observations`, `reg_crypto_wallet_allocation_holds`; [00002](../db/configuration/crypto/00002_crypto_outbound.sql), [00002](../db/configuration/crypto/00002_crypto_outbound.sql) |
| Внешние исходящие операции | Сеть, кошелёк, транзакция, сумма, классификация и решения | `reg_crypto_external_outflows`, `reg_crypto_external_outflow_actions`; [external_outflow.go](../configurations/crypto/domain/crypto/external_outflow.go) |

## Индекс учётных событий

Источник: `db/configuration/crypto/00004_crypto_custody.sql`, `configurations/crypto/domain/crypto/accounting_effect.go`.

| Таблица | Содержимое | Ограничения |
|---|---|---|
| reg_crypto_accounting_effects | Network/family/tx, kind, transaction-local ordinal, полный TRON trace hash, logical key | UNIQUE logical key и natural identity; ключ вычисляется SQL по versioned preimage |
| reg_crypto_accounting_effect_occurrences | Logical effect, block height/hash, нормализованные economics и amount | Один payload на effect/block; данные неизменяемы |
| reg_crypto_accounting_effect_evidence | Persisted transfer verification → occurrence | Один proof не перепривязывается; exact-evidence guard и deferred coverage |

Это неизменяемый индекс доказательств. Он не создаёт custody movements, не определяет текущую canonical generation и не разрешает merchant credit/dispatch. Исторические proofs без accountingIdentity остаются неизменными. Детали: [канонические контракты](reference/crypto-canonical-contracts.md).

Миграция [00004](../db/configuration/crypto/00004_crypto_custody.sql) добавляет финансовые связи и отдельный начальный suspense:

| Таблица | Назначение / ограничения |
|---|---|
| `reg_crypto_custody_effect_postings` | Один recorder владеет logical effect; block/recorder alias не разрешает повтор |
| `reg_crypto_custody_effect_recognitions` | Неизменяемые ссылки на точные wallet/token movement lines; не более одной стороны каждого направления |
| `reg_crypto_receipt_suspense_movements` | Приход gross по receipt; расход — распределение платежа или ручное зачисление (`CryptoMerchantCredit`); сторно возвращает сумму на receipt |
| `reg_crypto_receipt_suspense_balances` | Проекция нераспределённого остатка receipt/token |
| `reg_crypto_receipt_intake_audit` | Неизменяемая связь receipt, proof, posting owner и system actor |

Deferred constraints проверяют полный набор receipt/custody/suspense/recognition/audit/posted outbox при коммите. Изменения после финансового использования выполняются прямой миграцией с сохранением истории. См. [контракт входящего учёта](crypto/crypto-inbound-provider-accounting-design.md).

Миграция [00004](../db/configuration/crypto/00004_crypto_custody.sql) связывает `reg_crypto_wallet_fundings` с `occurrence_id` и `posting_id`; обе ссылки и `verification_id` — `NOT NULL`. Новые receipts используют occurrence вместо глобальной уникальности tx hash, поэтому разные доказанные effects одной tx учитываются раздельно. `reg_crypto_wallet_funding_audit` хранит funding/proof/posting/actor и запрещает UPDATE/DELETE. Funding receipt, recognition, physical movement, audit и один `CryptoWalletFunding.recorded` outbox обязательны в одном коммите. Двухсторонние SQL guards исключают пересечение funding и платежа по одному chain effect, в том числе при конкурентной вставке: обе стороны берут balance lock. CLI допускает только external funding platform-owned wallet и не создаёт merchant/fee/provider/cost movements. История требует forward migration после финансового использования.

Раздел миграции [00004](../db/configuration/crypto/00004_crypto_custody.sql) делает CryptoPayment распределением custody receipt. `doc_crypto_payments.receipt_id` ссылается на receipt перевода; проведённый платёж записывает расход невыясненных (gross), приход мерчанту (net) и processing fee по снимку тарифа, движений по кошельку у него нет. Отложенный инвариант `fn_crypto_assert_payment_attribution` требует точный набор текущего поколения и полную компенсацию предыдущих. `trg_crypto_payment_frozen_basis` после распределения замораживает receipt, invoice/merchant/network/wallet/token, gross, tx и тариф и запрещает удаление.

Миграция [00004](../db/configuration/crypto/00004_crypto_custody.sql) добавляет `reg_crypto_sweep_custody_bindings`: posting_id (PK/FK), sweep_id, line_id (UNIQUE/FK), period, actor=`sweep-settlement`, created_at. Binding immutable. Каждая final успешная строка имеет один posting generation 1, две principal recognition links, точные fee/cost facts и `CryptoSweep.custody_recognized` outbox с lineId/postingId. Deferred constraints защищают весь набор и запрещают раннее освобождение fee reservation.

Миграция [00004](../db/configuration/crypto/00004_crypto_custody.sql) добавляет `reg_crypto_treasury_custody_bindings`: posting_id (PK/FK), treasury_id (UNIQUE/FK), signing_authorization_id (FK), period, actor=`treasury-settlement`, created_at. Binding immutable. Один expense recognition, principal/revenue/fee/reservation outcome и outbox обязательны в одном коммите. AccountingTransferBasis поддерживает expense-side с controlled source и external ToAddress; пустой RecordType сохраняет прежний receipt-side контракт.

## AML и merchant custody

Миграция [00004](../db/configuration/crypto/00004_crypto_custody.sql) добавляет `reg_crypto_native_funding_custody_bindings`: posting/funding, period, системный actor и created_at. Binding immutable; partial unique `uq_crypto_native_funding_custody` закрепляет один generation 1 за funding document. Две точные controlled principal стороны, normalized settlement, fee/cost и `CryptoNativeFunding.custody_recognized` outbox обязательны в одном коммите. SQL замораживает intent и запрещает generic reversal, повторную payment attribution и Down после использования. История не переписывается; новые principal writes требуют independent indexed proof.

Объекты AML и custody подключаются через специализированные сценарии. Они расширяют финансовый и custody-контур, а не заменяют merchant/wallet ledger. Финансовые crypto movements append-only: корректировка добавляет компенсирующие записи, UPDATE/DELETE исходных движений запрещены.

В `cat_wallets` custody owner отделён от текущего lease/assignment. В DTO кошельков и платежей доступна AML display-проекция, а deposit rotation сохраняет immutable историю и retired intake. Заявка AML-вывода получает отдельный `reg_crypto_aml_withdrawal_plans`/lines: выбранный risk class, explicit acceptance, sources, completed/refunded amounts и snapshot. Эти поля нельзя выводить только из прежнего header `WithdrawalRequest`.

| Миграция | Назначение | Основные таблицы |
|---|---|---|
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Subjects, jobs, provider checks/reports, decisions и risk states | `reg_crypto_aml_subjects`, `reg_crypto_aml_jobs`, `reg_crypto_aml_provider_checks`, `reg_crypto_aml_reports`, `reg_crypto_aml_decisions`, `reg_crypto_wallet_risk_states`, `reg_crypto_withdrawal_risk_snapshots` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Неизменяемый владелец кошелька и network custody policy | `sys_crypto_custody_policies` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Accepted mappings, submit policy, локальные package grants/admissions | `sys_crypto_aml_provider_mappings`, `sys_crypto_aml_account_policies`, `reg_crypto_aml_package_credits`, `reg_crypto_aml_paid_admissions` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Verified effects, baselines, generations, очереди и изменения риска | `sys_crypto_aml_risk_policies`, `sys_crypto_aml_routing_scopes`, `reg_crypto_aml_decision_queue`, `reg_crypto_aml_wallet_baselines`, `reg_crypto_aml_effects`, `reg_crypto_aml_effect_checks`, `reg_crypto_aml_effect_chain_states`, `reg_crypto_aml_rescreen_requests`, `reg_crypto_aml_projection_queue`, `reg_crypto_aml_risk_changes` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Principal/fee inventory, internal allocations и применение evidence | `reg_crypto_aml_inventory_positions`, `reg_crypto_aml_internal_allocations`, `reg_crypto_aml_allocation_cancellations`, `reg_crypto_aml_inventory_facts`, `reg_crypto_aml_inventory_queue` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Operating capital, resource budgets, facts и cancellations | `reg_crypto_aml_resource_positions`, `reg_crypto_aml_operating_receipts`, `reg_crypto_aml_resource_budgets`, `reg_crypto_aml_resource_cancellations`, `reg_crypto_aml_resource_facts` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Batch policy, collector capacity и история партий | `sys_crypto_aml_batch_policies`, `reg_crypto_aml_batches`, `reg_crypto_aml_batch_events` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Enrolled provisioning identity и durable wallet provisions | `sys_crypto_aml_provisioning_identity`, `reg_crypto_aml_wallet_provisions` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Merchant pool watermarks, версии политик и intents | `sys_crypto_aml_pool_policies`, `reg_crypto_aml_pool_policy_versions`, `reg_crypto_aml_pool_intents`, `reg_crypto_aml_pool_intent_cancellations` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Watch coverage, независимый baseline preflight и observations | `reg_crypto_aml_watch_coverage`, `reg_crypto_aml_preflight_jobs`, `reg_crypto_aml_preflight_observations` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Activation resource budget и final cost guards | Дополняет существующие AML/resource guards, отдельных таблиц нет |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Durable dispatch starts и first-dispatch facts | `reg_crypto_aml_dispatch_starts`, `reg_crypto_aml_first_dispatches` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Class-specific withdrawal plans/lines/facts/events | `reg_crypto_aml_withdrawal_plans`, `reg_crypto_aml_withdrawal_lines`, `reg_crypto_aml_withdrawal_cancellations`, `reg_crypto_aml_withdrawal_facts`, `reg_crypto_aml_withdrawal_events` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Отдельный testnet AML emulator | `sys_crypto_aml_testnet_emulators` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Однократный testnet bootstrap и component openings | `reg_crypto_aml_testnet_bootstraps`, `reg_crypto_aml_testnet_openings` |
| [00003](../db/configuration/crypto/00003_crypto_aml.sql) | Opening operating resource, signed funding и exact authorization renewal | `reg_crypto_aml_authorization_renewals` |

Базовые классы риска — `low`, `medium`, `high`, `unknown`. Оценка сама не является разрешением расходования: проверяются полнота inventory, owner, evidence TTL, holds, batch и dispatch gates. Testnet opening не выдаётся за отчёт провайдера. Daily liquidity-address screening и reviewed снятие исторического high остаются планом.

Доменные контракты: [AML](../configurations/crypto/domain/crypto/aml), [custody](../configurations/crypto/domain/crypto/custody_policy.go), [merchant pools](../configurations/crypto/domain/crypto/merchant_pools.go). Подробные lifecycle и ограничения: [AML architecture](crypto/aml-kyt-architecture.md), [runtime](operations/crypto-aml-runtime.md), [outbound](operations/crypto-aml-outbound.md), [testnet bootstrap](operations/crypto-aml-testnet-bootstrap.md).

## Перечисления

Значения ниже взяты из строковых типов Go, используемых в описанных реквизитах, и регистраций метаданных. Наличие варианта не подтверждает поддержку соответствующего провайдера, стандарта токена или семейства сети в развёрнутом окружении.

| Тип / область | Значения | Источник |
|---|---|---|
| `crypto_fee.FeeType` | `processing`, `network`, `withdrawal`, `sweep` | [movement.go](../configurations/crypto/domain/registers/crypto_fee/movement.go) |
| `crypto_platform_cost.PlatformCostPurpose` | `sweep`, `withdrawal`, `treasury`, `activation`, `resource_rental`, `custody_loss` | [movement.go](../configurations/crypto/domain/registers/crypto_platform_cost/movement.go) |
| `crypto_platform_cost.PlatformCostType` | `chain_resource_rent`, `chain_network_fee`, `custody_loss` | [movement.go](../configurations/crypto/domain/registers/crypto_platform_cost/movement.go) |
| `entity.RecordType` | `receipt`, `expense` | [register.go](../internal/core/entity/register.go) |
| `contract.ContractType` | `supply`, `sale`, `other` | [model.go](../internal/domain/catalogs/contract/model.go) |
| `counterparty.CounterpartyType` | `customer`, `supplier`, `both`, `other` | [model.go](../internal/domain/catalogs/counterparty/model.go) |
| `counterparty.LegalForm` | `individual`, `sole_trader`, `company`, `government` | [model.go](../internal/domain/catalogs/counterparty/model.go) |
| `merchant.KYBStatus` | `pending`, `approved`, `rejected` | [model.go](../configurations/crypto/domain/catalogs/merchant/model.go) |
| `rate_source.SourceType` | `coingecko`, `manual` | [model.go](../internal/domain/catalogs/rate_source/model.go) |
| `token.TokenStandard` | `native`, `TRC-20`, `ERC-20`, `BEP-20`, `SPL`, `Jetton` | [model.go](../configurations/crypto/domain/catalogs/token/model.go) |
| `wallet.AllocationMode` | `transient`, `persistent` | [model.go](../configurations/crypto/domain/catalogs/wallet/model.go) |
| `wallet.ChainActivationStatus` | `unknown`, `activating`, `active`, `held`, `failed` | [model.go](../configurations/crypto/domain/catalogs/wallet/model.go) |
| `wallet.WalletRole` | `merchant_pool`, `liquidity_hot`, `network_fee`, `treasury` | [model.go](../configurations/crypto/domain/catalogs/wallet/model.go) |
| `wallet.WalletStatus` | `free`, `leased`, `assigned`, `sweep_pending`, `sweeping`, `frozen` | [model.go](../configurations/crypto/domain/catalogs/wallet/model.go) |
| `wallet.WalletTier` | `pool`, `hot`, `warm`, `cold` | [model.go](../configurations/crypto/domain/catalogs/wallet/model.go) |
| `crypto.ChainFamily` | `tron`, `evm`, `ton`, `solana` | [chain.go](../configurations/crypto/domain/crypto/chain.go) |
| `crypto.FeeDirection` | `processing`, `withdrawal`, `payout`, `settlement`, `refund` | [fee_config.go](../configurations/crypto/domain/crypto/fee_config.go) |
| `crypto.FinalityMode` | `confirmations`, `protocol_finalized`, `confirmations_or_finalized` | [chain.go](../configurations/crypto/domain/crypto/chain.go) |
| `crypto_invoice.CreationSource` | `merchant_api`, `portal`, `system` | [model.go](../configurations/crypto/domain/documents/crypto_invoice/model.go) |
| `crypto_invoice.InvoiceKind` | `payment`, `top_up` | [model.go](../configurations/crypto/domain/documents/crypto_invoice/model.go) |
| `crypto_invoice.InvoiceStatus` | `created`, `partially_paid`, `paid`, `confirmed`, `completed`, `underpaid`, `expired`, `cancelled`, `reversed` | [model.go](../configurations/crypto/domain/documents/crypto_invoice/model.go) |
| `crypto_network_operation.OperationType` | `wallet_activation` | [model.go](../configurations/crypto/domain/documents/crypto_network_operation/model.go) |
| `crypto_network_operation.Status` | `broadcast`, `succeeded`, `reverted` | [model.go](../configurations/crypto/domain/documents/crypto_network_operation/model.go) |
| `crypto_payment.PaymentStatus` | `detected`, `confirming`, `confirmed`, `settled`, `reorged`, `replaced`, `failed` | [model.go](../configurations/crypto/domain/documents/crypto_payment/model.go) |
| `crypto_provider_balance_operation.DecisionMode` | `independent`, `admin_self` | [decision.go](../configurations/crypto/domain/documents/crypto_provider_balance_operation/decision.go) |
| `crypto_resource_rental.CostStatus` | `unknown`, `recorded`, `partially_refunded`, `refunded`, `held` | [model.go](../configurations/crypto/domain/documents/crypto_resource_rental/model.go) |
| `crypto_resource_rental.Status` | `created`, `ordering`, `delegated`, `active`, `reclaiming`, `closed`, `failed`, `held` | [model.go](../configurations/crypto/domain/documents/crypto_resource_rental/model.go) |
| `crypto_sweep.SweepStatus` | `created`, `signed`, `broadcast`, `confirmed`, `partial_failed`, `held` | [model.go](../configurations/crypto/domain/documents/crypto_sweep/model.go) |
| `crypto_withdrawal.WithdrawalStatus` | `created`, `signed`, `broadcast`, `confirmed`, `failed` | [model.go](../configurations/crypto/domain/documents/crypto_withdrawal/model.go) |
| `outbound_settlement.ChainResult` | `SUCCESS` | [status.go](../configurations/crypto/domain/documents/outbound_settlement/status.go) |
| `outbound_settlement.Status` | `unknown`, `repairing`, `recorded`, `not_applicable`, `held` | [status.go](../configurations/crypto/domain/documents/outbound_settlement/status.go) |
| `treasury_withdrawal.Status` | `pending_signature`, `pending_approval`, `approved`, `signing`, `broadcast`, `confirmed`, `held`, `rejected`, `failed` | [model.go](../configurations/crypto/domain/documents/treasury_withdrawal/model.go) |
| `withdrawal_request.Status` | `pending_signature`, `pending_approval`, `approved`, `signing`, `broadcast`, `confirmed`, `held`, `rejected`, `failed`, `partially_completed` | [model.go](../configurations/crypto/domain/documents/withdrawal_request/model.go) |
| `integrations.Provider` | `alchemy`, `infura`, `drpc`, `coingecko_demo`, `tron_api`, `chainstack`, `getblock`, `getblock_net`, `testnet_aml`, `telegram`, `smtp`, `resource_api` | [model.go](../internal/domain/integrations/model.go) |

Список вариантов `integrations.Provider` в [integrations.go](../internal/platformcontent/integrations.go) строится при сборке приложения (`configuration.Compose`) из его каталога интеграций — у крипто это `cryptointegrations.Catalog()`. Возможность создания и поддерживаемые назначения определяет definition: не каждый enum доступен обычному Create API; `testnet_aml` настраивается доверенным control plane. `rate_source.SourceType` получает варианты через [catalogs.go](../internal/platformcontent/catalogs.go).

Часть закрытых наборов хранится обычными строками, а не именованными перечислениями: режимы и статусы корректировок, типы операций провайдера, роли RPC. Их допустимые значения задаются валидацией и SQL-ограничениями. `outbound_settlement.ChainResult` хранит нормализованный результат сети; объявленная константа `SUCCESS` не ограничивает весь набор возможных результатов.

| Объект / реквизит | Значения | Источник |
|---|---|---|
| Операция баланса провайдера: операция | `opening`, `funding`, `adjustment`, `refund`; текущая валидация разрешает `opening`, остальные требуют отдельного подтверждённого сценария | [model.go](../configurations/crypto/domain/documents/crypto_provider_balance_operation/model.go) |
| Операция баланса провайдера: статус | `pending_approval`, `approved`, `posted`, `rejected` | [model.go](../configurations/crypto/domain/documents/crypto_provider_balance_operation/model.go) |
| Подключение RPC: роль | `rpc`, `indexer`, `fullnode`, `solidity` | [00001](../db/configuration/crypto/00001_crypto_core.sql) |
| Аренда ресурсов: ресурс / режим | `energy`, `bandwidth` / `fixed` | [00002](../db/configuration/crypto/00002_crypto_outbound.sql) |
| Пополнение сетевой комиссии: статус хранения | `created`, `reserved`, `signed`, `broadcast`, `solidified`, `settled`, `retry_wait`, `held`, `failed` | [00001](../db/configuration/crypto/00001_crypto_core.sql) |
| Учётная криптокорректировка: режим / согласование | `payment_reversal`, `wallet_balance` / `two_person`, `direct` | [00001](../db/configuration/crypto/00001_crypto_core.sql) |

## Настройки — аналог констант

Настройки арендатора хранятся одной записью в `sys_settings`, а в модели сгруппированы по подсистемам. Источник: [model.go](../internal/domain/settings/model.go).

| Группа | Путь реквизита | Тип | Назначение |
|---|---|---|---|
| Общие | `general.timezone` | Строка | Часовой пояс IANA |
| Производительность | `performance.batchConcurrency` | Целое | Параллелизм пакетных операций |
| Курсы валют | `exchangeRates.sourceId` | Ссылка → Источники курсов, допускает null | Выбранный источник курсов |
| Дата запрета изменения | `periodLock.date` | Строка | Документы с этой датой и раньше закрыты |
| Служебные | `version`, `updatedAt` | Целое; дата и время | Версия и дата изменения настроек |

Настройки конфигурации [объявляет сама конфигурация](systems/settings-system.md#настройки-конфигурации), каждая группа хранится строкой `sys_configuration_settings`:

| Конфигурация | Группа | Реквизит | Тип | Назначение |
|---|---|---|---|---|
| Торговля и сервис | `customer_orders` «Заказы покупателей» | `newOrderStateId` | Ссылка → Состояния заказов покупателей | Состояние нового заказа |

Реквизиты организации и её учётная политика хранятся в справочнике «Организации». Политики сетей и пулов кошельков описаны среди регистров сведений. Дополнительные настройки среды находятся в конфигурации приложения и не являются объектами метаданных арендатора.

## Отчёты и варианты

### Журнал документов — `document-journal`

Единственный встроенный декларативный набор данных в `AllDatasets`. Источник: [report_datasets.go](../configurations/crypto/content/report_datasets.go).

| Элемент | Состав |
|---|---|
| Источники | `crypto_invoice`, `crypto_payment`, `crypto_withdrawal`, `treasury_withdrawal` |
| Измерения | Тип документа, дата; скрытые ID токена и точность токена |
| Ресурс | Сумма с суммированием; для инвойса — `expected_amount`, для остальных источников — `amount` |
| Реквизиты | Номер, проведённость, мерчант, токен, скрытые ID и комментарий |
| Параметры | `from_date`, `to_date`, `posted` |
| Сортировка | Дата по убыванию |
| Выгрузка | CSV, XLSX |

В журнал входят четыре перечисленных типа документов. Представления остатков, курсов, сверки и панели мониторинга обслуживаются отдельными API; они не объявлены дополнительными наборами данных `AllDatasets`.

### Сохранённые варианты отчётов

Таблица: `sys_report_variants`. Источник: [model.go](../internal/domain/reports/variants/model.go).

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Ссылка | `ID` / `id` | UUID | — |
| Набор данных отчёта | `DatasetKey` / `datasetKey` | Строка | — |
| Наименование | `Name` / `name` | Строка | — |
| Автор | `AuthorID` / `authorId` | Ссылка → Пользователи; допускает null в модели | — |
| Видимость | `Visibility` / `visibility` | Перечисление `variants.Visibility` | — |
| Основной | `IsDefault` / `isDefault` | Булево | — |
| Настройки варианта | `Config` / `config` | Структура `VariantConfig` | — |
| Пометка удаления | `DeletionMark` / `deletionMark` | Булево | — |
| Версия | `Version` / `version` | Целое число | — |
| Дата создания | `CreatedAt` / `createdAt` | Дата и время | — |
| Дата изменения | `UpdatedAt` / `updatedAt` | Дата и время | — |

Состав `Config` — `VariantConfig`:

| Реквизит | Поле модели / JSON | Тип | Особенности |
|---|---|---|---|
| Выбранные поля | `SelectedFields` / `selectedFields` | Массив `string` | — |
| Видимые колонки | `VisibleColumns` / `visibleColumns` | Массив `string` | — |
| Группировки | `GroupBy` / `groupBy` | Массив `string` | — |
| Колонка сортировки | `SortColumn` / `sortColumn` | Строка; допускает null в модели | — |
| Направление сортировки | `SortDirection` / `sortDirection` | Строка | — |
| Отборы | `Filters` / `filters` | Структура / JSON | — |
| Расширенные отборы | `AdvancedFilters` / `advancedFilters` | Массив `filter.Item` | — |

Видимость варианта: `personal`, `shared`, `system`.

## Обработки

Обработка (`processing`) объединяет параметры, временные строки и команды одного сценария. Платформа собирает отдельную ветку метаданных из [объявлений SDK](../pkg/sdk/registry/processing.go). У обработки нет обязательной таблицы, списка записей и стандартных операций CRUD. Её ключ нельзя использовать как тип ссылки на объект.

Платформа, база и надстройка используют один реестр. Надстройка добавляет собственные ключи. Для изменения реализации базы нужна объявленная базой точка расширения. Повтор ключа при сборке останавливает запуск. Ключи обработки и команды начинаются со строчной латинской буквы, допускают цифры и подчёркивания, длина до 38 символов.

### Регистрация в конфигурации

В примере `reg` имеет тип `*registry.Registry`. Пакеты `registry`, `processing` и `operation` находятся в `pkg/sdk`. У команд одной обработки общий тип параметров.

```go
type Line struct {
    Article string `json:"article" meta:"label:Артикул" binding:"required"`
}
type Params struct {
    Items []Line `json:"items" meta:"label:Строки" binding:"required,min=1,dive"`
}

reg.RegisterProcessing(registry.Processing[Params]{
    Key: "articles", Label: "Проверка артикулов", Subsystem: "Склад",
    Validate: checkAccess,
    Commands: []processing.Command[Params]{
        {Key: "check", Label: "Проверить", Run: check},
        {Key: "apply", Label: "Применить", Restricted: true, Sensitive: true,
            Preview: preview, Background: apply, Mode: operation.Batched},
    },
})
```

- `Validate(ctx, params) error` проверяет общие условия и доступ к данным при предпросмотре, при запуске и в каждой фоновой попытке. Проверка должна быть без побочных эффектов. Обязательны явные имена `json`. Платформа отвергает неизвестные поля и проверяет `binding` в шапке и строках. Ошибка называет поле его подписью, а в `details` передаёт `field`, `tablePart` и `row`. `Command.Validate` дополняет общую проверку для одной команды и выполняется после неё в тех же случаях.
- `Preview` и `Run` принимают `context.Context` и `Params`, возвращают `(processing.Result, error)`. Предпросмотр выполняется в транзакции только для чтения. Синхронная команда фиксирует изменения и результат в одной транзакции. `processing.Output(message, data)` добавляет типизированные данные к сообщению. `Result.Page` — готовая HTML-страница: форма показывает её во фрейме без скриптов и печатает по кнопке ([этикетки](systems/printing-system.md#этикетки-и-ценники)).
- `Background` получает `operation.Run[Params]` с параметрами в `Options`. Для команды задают один из `Run` и `Background`. Команда только с `Preview` ничего не меняет и не хранит: форма показывает для неё одну кнопку с её названием, маршрут `run` отвечает 404, `Sensitive` недопустим. Фоновый режим по умолчанию — `operation.Atomic`. Воркеры `all` и `configuration` поднимают очереди автоматически. `QueueKey(ctx, params)` задаёт очередь запуска: запуски с одним ключом идут друг за другом, с разными — параллельно, не больше двух на команду в одном процессе воркера. Ключ строят из параметров или пользователя, чтобы повтор запроса дал тот же ключ. Без `QueueKey` у команды одна очередь на тенант. Подробности о контрольных точках и внешних действиях есть в [правилах фоновых операций](systems/transactions.md#фоновые-операции).
- Итог фоновой команды записывается в журнал событий (`processing.finished`). Автор получает уведомление со ссылкой на запуск. Об отмене он узнаёт, только если запуск отменил администратор.
- Право `processing:<ключ>:run` открывает обработку. `Restricted` дополнительно требует `processing:<ключ>:<команда>`, поэтому ключ `run` для такой команды зарезервирован. `Sensitive` включает `SensitiveActionGuard` для действия `processing.<ключ>.<команда>` при запуске. Перед каждой попыткой воркер загружает текущие права и профиль автора.
- Права обработки не предоставляют доступа к объектам. Обработчик читает их через `readaccess.FromContext(ctx)` и прикладные сервисы с проверкой RLS, политик полей и CEL. Запись проходит через сервисы объектов. Возвращайте только разрешённые данные. Параметры фоновых команд и итоги хранятся в базе тенанта, поэтому туда нельзя помещать секреты.

### Внутренние записи обработки

Если обработка хранит собственные записи, `registry.ProcessingPolicy[T](reg, key, label, owner)` добавляет их поля в метаданные профилей доступа с типом `processing`. `owner` — ключ обработки, `key` — уникальный ключ записи. Объявление не создаёт CRUD-маршрутов, пунктов меню или страниц списка. Эти поля не предлагаются как фильтры общего списка. Владелец применяет [политики записей и полей](systems/auth-security.md#внутренние-записи-обработки) в своих командах. Для подбора связанных объектов служит `SearchEntities` с целями `readaccess.SearchTarget`.

Перед возвратом сохранённого результата повторной синхронной команды платформа вызывает необязательный `Recheck(ctx, params, result) error`. Он проверяет текущий доступ за пределами исходной транзакции. Не записывайте данные повторно. [Пример обращений](trade/architecture.md#обращения-клиентов) возвращает только ID и запрашивает актуальные данные отдельным предпросмотром.

### Файл в параметрах

```go
type Params struct {
    File id.ID `json:"file" meta:"label:Файл прайса,type:file" binding:"required"`
}
```

- Поле файла одно и стоит в шапке. Значение — ID файла, который автор уже передал через `POST /processings/:key/files`. Платформа проверяет, что файл передан целиком и принадлежит автору.
- Фоновая команда получает файл в `run.File`. В предпросмотре и в `Background` его читают как таблицу функции [`importing.SampleTemporary` и `importing.OpenTemporary`](../pkg/sdk/importing/importing.go). `OpenTemporary` принимает `run.File`: так платформа считает прочитанные байты и сверяет хеш за один проход. Это адаптер, поэтому место ему в `infrastructure` конфигурации.
- Файл остаётся у автора после любого запуска: его можно проверить, исправить параметры и загрузить без повторной передачи. Через 24 часа после последнего использования файл удаляется. Для постоянного хранения есть [файлы объектов](systems/attachments.md).
- Пример — [загрузка прайсов](automotive/price-lists.md).

### Формы и маршруты

Общий список `/processings`, меню и палитра показывают доступные обработки по подсистемам. Страница `/processings/:key` строит поля и табличные части из метаданных. Для собственного сценария конфигурация вызывает [`registerProcessingForm(key, Component)`](../frontend/lib/processing-forms.ts) при старте. Компонент получает параметры, доступные команды, `execute` и результат. Страница отдаёт форме всю ширину. Сверху форма ставит [`ProcessingToolbar`](../frontend/components/shared/processing-toolbar.tsx): поля отбора в `ToolbarField`, следом главная команда, справа в `actions` — «Печать», «Обновить» и другие действия с показанным. Полоса остаётся на виду при прокрутке и сама добавляет подсказку с описанием обработки; в окне и в карточке та же форма рисует её обычной строкой. Заголовок и обёртку с отступами форма не рисует. Поля ввода в самой форме раскладывает `PROCESSING_FIELDS`, таблицы занимают всю ширину. Третий аргумент — экран итога фонового задания: он показывается вместо данных в JSON и может запустить следующую команду с исправленными параметрами. Параметры, временные строки и последний результат хранятся, пока открыта вкладка, и переживают переход в другую. Под формой обработки с фоновыми командами показаны последние 50 запусков.

| Маршрут относительно `/api/v1` | Назначение |
|---|---|
| `GET /meta/processings` | Ветка метаданных с доступными командами |
| `GET /processings` и `GET /processings/:key` | Список и описание формы |
| `POST /processings/:key/commands/:command/preview` | Необязательный предпросмотр. Тело запроса — объект параметров |
| `POST /processings/:key/commands/:command/run` | Те же параметры и заголовок `Idempotency-Key`. Ответ `200` с `result` или `202` с `jobId` |
| `POST /processings/:key/files` | Начать передачу файла: имя, размер и SHA-256. Ответ содержит ID, размер и число частей |
| `PUT /processings/:key/files/:id/chunks/:n` | Часть файла: `content` в base64 и `sha256` |
| `GET /processings/:key/jobs?offset=0&limit=50` | Фоновые запуски обработки, новые первыми: свои, администратору — все, с именами авторов |
| `GET …/jobs/:id` и `GET …/jobs/:id/errors?after=0&limit=100` | Состояние, результат и ошибки строк. Курсор — `seq` последней ошибки |
| `GET …/jobs/:id/parameters` | Параметры, с которыми запущено задание |
| `POST …/jobs/:id/cancel` | Запрос отмены. Маршруты задания требуют прав команды и доступны автору и администратору |

«Поиск ссылок на объект» и «Удаление помеченных объектов» открывают `/admin/find-references` и `/admin/marked-objects`. Они сохраняют [системные маршруты](../internal/infrastructure/http/v1/routes_system.go), проверку `system:admin` или полномочий системного администратора и отдельное подтверждение удаления. Через общий `run` вызвать их нельзя.

### Групповое изменение справочников

Пользователь отмечает строки в списке справочника, выбирает «Изменить реквизиты…» на панели отмеченных строк, в меню «Еще» или в контекстном меню, указывает новые значения и проверяет их. Это обработка платформы `change_catalog` ([mass_edit.go](../internal/infrastructure/http/v1/mass_edit.go), [форма](../frontend/components/shared/mass-edit-form.tsx)).

Реквизиты открывает регистрация справочника или надстройки по именам `json`:

```go
reg.RegisterCatalog(registry.Catalog[item.Item](presentation).MassEdit("parentId", "manufacturer", "vatRateId"))

var ItemExtension = registry.Extend[item.Item, item_automotive.ItemAutomotive](Name, Group).MassEdit("brandId")
```

Открывайте только то, что имеет один смысл для многих объектов: группу, ставку НДС, отсрочку. Неподходящее поле останавливает сборку приложения. Сейчас открыты:

| Справочник | Реквизиты |
|---|---|
| Контрагенты | группа, тип |
| Договоры | срок действия, отсрочка, вид цен (`trade`) |
| Номенклатура (`trade`) | группа, производитель, ставка НДС, ценовая группа, группа аналогов, бренд (`automotive`) |

- **Предпросмотр** показывает старые и новые значения и фиксирует идентификаторы и версии. Он проверяет значения и `Validate`, но не хуки сервиса: их ошибки видны в итоге. За один раз можно изменить до 1000 объектов.
- **Запуск** принимает только строки с версиями из предпросмотра и не повторяет отбор. Форма отправляет объекты, которые изменятся.
- Каждый объект записывается через сервис справочника в своей транзакции: версия, `Validate`, хуки, журнал событий. Нужны права `processing:change_catalog:run`, чтение и изменение справочника. Действуют RLS, политики полей и CEL.
- Объект пропускается с причиной, если его версия изменилась, он недоступен, правило его не приняло или значения уже такие. Остальные продолжают меняться.
- Отмена останавливает оставшуюся работу, записанные изменения сохраняются. Повтор после сбоя воркера продолжает со следующего объекта.
- Страница запуска показывает итог по каждому объекту: изменён, пропущен, ожидает или не обработан. Запуски по одному справочнику идут друг за другом.

## Служебные объекты платформы

В терминах 1С это вспомогательные справочники, настройки, регистры и обработки. В Metapus они реализованы отдельными подсистемами; следующие строки дают карту объектов без полного перечня технических колонок.

| Подсистема / объекты | Основные реквизиты | Хранение / описание |
|---|---|---|
| Пользователи | ID, email, имя, активность, роли, параметры аутентификации | `auth_users`; [auth/model.go](../internal/domain/auth/model.go) |
| Роли и разрешения | Код, имя, ресурс, действие, связи пользователей и ролей | `auth_roles`, `auth_permissions`, `auth_user_roles`, `auth_role_permissions`; [auth-security.md](systems/auth-security.md) |
| Профили безопасности | Имя, измерения доступа, политики полей, правила, пользователи | `auth_security_profiles`, `auth_security_profile_dimensions`, `auth_security_profile_field_policies`, `auth_security_policy_rules`, `auth_user_security_profiles`; [model.go](../internal/domain/security_profile/model.go) |
| Нумераторы | Ключ последовательности и счётчик; правила префикса и периода | `sys_sequences`; [numerator.md](systems/numerator.md) |
| Автоматизация | Правила, расписания, каналы, подписчики, аккаунты, запуски, история | `sys_automation_rules`, `sys_automation_schedules`, `sys_automation_channels`, `sys_automation_subscribers`, `sys_automation_accounts`, `sys_automation_runs`, `sys_automation_history`; [automation-engine.md](systems/automation-engine.md) |
| Уведомления | Пользователь, событие, содержимое, прочтение | `sys_notifications`; [realtime-notifications.md](systems/realtime-notifications.md) |
| Фоновые задания | Имя задания, статус, начало, окончание, результат / ошибка | `sys_worker_jobs`; [worker-reliability.md](operations/worker-reliability.md) |
| Настройки пользователя и списков | Пользователь, ключ настройки, конфигурация представления | `sys_user_preferences`, `sys_list_views`; [settings-system.md](systems/settings-system.md) |
| Аудит и события | Объект, действие, автор, момент, детали | `sys_event_log`; [infrastructure-layer.md](systems/infrastructure-layer.md#журнал-событий) |
| Надёжная доставка | Исходящие события, попытки, статус, повтор; ключи идемпотентности | `sys_outbox`, `sys_outbox_dlq`, `sys_idempotency`, `sys_merchant_events`, `sys_webhook_delivery_jobs`, `sys_webhook_deliveries` |

## Источники и актуализация

| Источник | Что определяет |
|---|---|
| [configurations/crypto/content/register.go](../configurations/crypto/content/register.go) | Полный состав встроенных справочников, документов, маршрутов регистров и наборов данных |
| [platformcontent](../internal/platformcontent/), [catalog_registrations.go](../configurations/crypto/content/catalog_registrations.go), [integration_registrations.go](../configurations/crypto/content/integration_registrations.go), [document_registrations.go](../configurations/crypto/content/document_registrations.go) | Имена объектов, ключи прав, представления, команды и варианты перечислений |
| [internal/core/entity](../internal/core/entity), [internal/domain/catalogs](../internal/domain/catalogs), [internal/domain/documents](../internal/domain/documents) | Базовые и предметные реквизиты, типы, табличные части, источники движений |
| [internal/metadata/inspector.go](../internal/metadata/inspector.go) | Построение метаданных из Go-структур и тегов `meta` / `json` |
| [internal/infrastructure/http/v1/dto](../internal/infrastructure/http/v1/dto) | Поля чтения и записи фактического HTTP-контракта |
| [db/migrations](../db/migrations) | Физические таблицы, дополнительные служебные поля, ключи и ограничения |

При добавлении объекта обновляются дерево конфигурации и соответствующий раздел. При изменении модели сверяются реквизиты, коллекции и перечисления; при изменении миграций — ключи, ресурсы и отдельные сценарии. Классификация регистра определяется назначением данных, а не одним только префиксом таблицы.

Для проверки развёрнутой конфигурации доступны `GET /api/v1/meta/entities` (состав), `GET /api/v1/meta` (определения общего реестра) и `GET /api/v1/meta/:name` (конкретный объект с добавленными пользовательскими реквизитами). Эти методы не включают автоматически все таблицы и объекты отдельных сценариев.

## Исполнение и восстановление криптоопераций

### Merchant withdrawal recognition

Миграция [00004](../db/configuration/crypto/00004_crypto_custody.sql) определяет immutable `reg_crypto_withdrawal_custody_bindings`: posting_id (PK/FK), withdrawal_id (UNIQUE/FK), request_id (FK/index), nullable line_id (UNIQUE/FK), signing_authorization_id (FK), merchant_debit_line_id (FK), period, actor=`withdrawal-settlement`, created_at. Один outgoing principal owner связывается с исходным debit-first расходом без второго merchant debit. Actual fee/cost записываются на request/AML line basis, physical principal — на CryptoWithdrawal.

В `reg_crypto_aml_withdrawal_facts` `expense_movement_id` допускает NULL: у failed fact он NULL, success обязан ссылаться на exact recognized expense; это закреплено CHECK. Отдельной refund-ссылки нет: failed withdrawal возвращает средства мерчанту через `WithdrawalRequest`, без physical movement. Valid-fact view принимает только этот контракт; materialized inventory уменьшает только успешную долю. Principal reservations остаются active на broadcast и становятся consumed/released только с final outcome. SQL защищает original merchant debit, frozen financial basis, fee/principal/refund/outbox set и expected owner.

### Custody loss recognition

[00004](../db/configuration/crypto/00004_crypto_custody.sql) подключает CryptoCustodyAdjustment к registry: он сохраняет loss expense/cost и maker-checker, но требует exact indexed outgoing proof и shared registry owner. Detection/classification не создают финансовых движений.

Immutable `reg_crypto_custody_loss_bindings`: posting_id (PK/FK), adjustment_id (UNIQUE/FK), external_outflow_id (UNIQUE/FK), maker_id/checker_id (разные), period, created_at. Principal и cost получают отдельные стабильные line IDs и общий period из binding. Physical expense, custody-loss cost, checker action audit, reconciliation request, final decision и outbox обязательны в одном коммите. Posting transaction stamp включает новые CryptoCustodyAdjustment lines; исторические movements не обновляются. SQL защищает exact set, immutable basis, generic compensation и ownership через aliases.

### Network fee recognition

[00004](../db/configuration/crypto/00004_crypto_custody.sql) добавляет отдельную независимую fee role; [NetworkFeeProof](../configurations/crypto/domain/crypto/network_fee_proof.go) не подменяет transfer proof.

| Объект | Новые реквизиты / назначение |
|---|---|
| `reg_crypto_fee_reservations` | Признание требует independent fee proof и полного financial set |
| `reg_crypto_network_fee_proofs` | Immutable effect key, network/tx/family/payer/native asset/block/outcome/total/digest/confirmations, structured evidence с components и двумя независимыми sources, verified/created time |
| `reg_crypto_network_fee_bindings` | Immutable reservation/effect/proof/settlement, recorder, generation=1, nullable physical/cost line IDs при fee=0, общий period |
| `reg_crypto_chain_settlements` | Nullable `network_fee_reservation_id`; normalized components точно совпадают с proof |
| `doc_crypto_network_operations` | Nullable `network_fee_reservation_id`, API `networkFeeReservationId`; признанная activation использует stable line IDs/FinalizedAt и не допускает generic unpost |
| `reg_crypto_fee_reservation_events` | Nullable `transition_txid`, заполняемый БД для новых events; replacement требует old/new hash/fingerprint события в том же transaction, исторические события не меняются |

NativeFunding читает fee accounting version как внутреннюю метаинформацию для строгого terminal replay; она не входит в публичный JSON. Никакого merchant net, fee income или provider credit признание network fee не создаёт. История не принимается автоматически; reorg/compensation требуют отдельного workflow.

### Expected transfer routing

[00004](../db/configuration/crypto/00004_crypto_custody.sql) не переписывает expected effects, старые event-index matches или финансовую историю.

| Таблица | Назначение |
|---|---|
| `reg_crypto_expected_transfer_requests` | Immutable expected effect → original basis owner, первое полное экономическое observation, requested time; требует один settlement_requested outbox |
| `reg_crypto_expected_transfer_routes` | Immutable logical accounting effect → один expected effect/original owner, первый independent indexed proof |
| `reg_crypto_expected_transfer_evidence` | Immutable proof → logical route; новые aliases/occurrences не создают денег |
| `sys_crypto_expected_transfer_deliveries` | Mutable operational projection: next attempt, delivered time, attempts, version; отдельна от immutable producer facts |

Таблицы содержат transaction/deletion metadata. Append-only guard защищает факты маршрутизации. Учёт и проверку доступного остатка выполняет владелец исходной операции.

### Блокировки и повтор исполнения

- `fn_crypto_lock_custody_scopes` и `fn_crypto_lock_custody_wallets` берут полный owner/network scope set до wallets. Withdrawal включает scope заявки. Селекторы withdrawal/sweep, draft linking и activation coordinator берут ресурсы до workflow rows. Try-lock освобождает частичный набор при занятости, sweep заново проверяет eligibility на свежем statement snapshot.
- `fn_crypto_try_lock_funding_confirmation` атомарно захватывает scopes, wallets и funding row либо пропускает занятый funding. Native-funding mutations и expected-transfer nudge используют общий preflight внутри транзакции. Bulk sweep maintenance работает по фиксированному набору кандидатов.
- Replacement и публикация authorization получают полный execution resource prefix перед записью. AML использует line basis. Replacement требует текущего состояния и точного signed predecessor. Signed-envelope replay проверяет полный signing tuple, единственный expected transfer и canonical payload, сохраняя исходный deadline. Fee replay проверяет outcome, components и movements, сохраняя исходный accounting period. Pending collision требует сверки.
- AML approval, rejection, cancellation и expiry получают request/execution advisories и scopes/wallets перед request rows. После ожидания проверяют состав ресурсов повторно. Capture/ack и планирование используют read committed. Повтор cancellation сохраняет исходных actor/reason, credit создаётся только по ранее неучтённым remainder facts.

### Активация и аренда ресурсов

| Объект | Защита |
|---|---|
| Activation task | Неизменяемые ID/network/wallet/created_at и однократно привязанная operation. Порядок блокировок — task/operation advisories → policy → scopes/wallets → task row. Terminal replay сохраняет основание. Resource release сверяет исходные reason/event или завершение связанной аренды. |
| `doc_crypto_resource_rentals.maintenance_claim_token` | Новый token на каждую попытку. State, close и release проверяют token и время lease по часам БД после account → rental locks. |
| `reg_crypto_account_activations.cost_claim_token` | Token привязан к repairing lease. Completion проверяет claim и linked identity до fee writes. Authoritative finality завершает операцию и отзывает repair token. |
| `reg_crypto_activation_dispatches` | Неизменяемая связь authorization, activation, phase, claim, network и fingerprint. Один Sign фиксируется до внешнего подписания. Неизвестный результат удерживает fee reserve. Позднее доказательство сохраняет исходную привязку. Pool slot и fee reserve создаются в serializable transaction, state/dispatch используют read committed. |
| `CryptoNetworkOperation` | Metadata, protection и posting получают тот же префикс блокировок, что activation finality. В набор входят текущие, предложенные и исторические wallets. Состав ресурсов и право ручного изменения проверяются под locks. Document paths используют read committed и явную транзакцию для FOR UPDATE. |
| Аренда и allocation settlement | Provider account блокируется до rental row, rental row — до allocation settlement. Повтор charge/refund сверяет полный provider/platform set и исходные usage/outcome. Cumulative refund только растёт в пределах gross. Pending или противоречивое состояние требует сверки. |

### Первое основание и операционная проекция

| Объект | Что хранится и проверяется |
|---|---|
| Заявка на сверку | Неизменяемые network/wallet/token, source type/ID и `requested_at`. Для native funding и custody adjustment target сверяется с исходным документом. Native source/destination requests создаются атомарно. Статус, attempts и lease хранятся в операционной проекции. |
| `reg_crypto_reorg_compensations.request_basis` | Повтор проверяет исходное основание, payment/incident/block и полный набор сторно трёх регистров. Incident сохраняет первое наблюдение и проверяет payment owner. |
| Operational holds | Go и SQL сериализуют owner по network/wallet cohort под read committed без ожидания. Повтор сверяет исходные acquisition details и resolution actor/reason. Новое finding создаёт отдельный lifecycle, а последующие измерения хранятся отдельно от первого основания. |
| Pool intent и watch coverage | Отмена сверяет исходных actor/reason. Coverage сохраняет первое подтверждение адреса и актива. После ожидания блокировки проверяются текущая watcher identity и срок lease по часам БД. |
| `reg_crypto_aml_decisions.evaluated_at` и `sys_invoice_reconciliation_drift` | Решение сохраняет исходное время оценки. Первый инцидент и его acknowledgement остаются в истории. Новый эпизод после устранения открывается после двух наблюдений. |
| `reg_crypto_aml_preflight_attempts` | Job хранит начальные версии, каждая попытка — собственное основание. Callback сверяет полный basis и текущий claim token. Checkpoint читается вне транзакции. Activation queue выбирает готовую сеть и повторно проверяет fixed target. |
| `sys_crypto_block_ingestion` | `registration_basis` и `activation_basis` хранят первую границу shadow и financial reader. Pause/resume сохраняет границу. Financial mode требует `activated_at`, watchers проверяют актуальность asset metadata и owner. |
| External outflow | `initial_basis` сохраняет первое основание и исходных catalog owners. Наблюдения обновляют номер блока, hash и confirmations согласованно. Решения classification/approval/rejection/resolution сверяют сохранённое основание и текущего владельца. Точный повтор возвращает исходный результат. |
