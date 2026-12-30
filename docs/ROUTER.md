# Навигатор документации Metapus

> **TL;DR:** Точка входа для разработчиков и ИИ-агентов. Найдите нужную тему по директории или задаче.

> **Тип:** Reference
> **Аудитория:** All
> **Связанные:** [meta/00-doc-standard.md](meta/00-doc-standard.md)

---

## 1. Путеводитель (Guide)
Читается по порядку для погружения в проект.

| Файл | Описание | Ключевые слова |
|------|----------|----------------|
| [guide/01-overview.md](guide/01-overview.md) | Обзор платформы, стек, манифест | metapus, erp, обзор, манифест, стек |
| [guide/02-architecture.md](guide/02-architecture.md) | Clean Architecture, слои, Code is Metadata | clean architecture, слои, core, domain, infrastructure |
| [guide/03-project-structure.md](guide/03-project-structure.md) | Структура директорий проекта | cmd, internal, pkg, папки, структура |
| [guide/04-request-lifecycle.md](guide/04-request-lifecycle.md) | Жизненный цикл HTTP-запроса, middleware | request, middleware, error handler, lifecycle |

## 2. Глубокое погружение (Systems)
Архитектура подсистем. Читается по мере необходимости.

| Файл | Описание | Ключевые слова |
|------|----------|----------------|
| [systems/auth-security.md](systems/auth-security.md) | Аутентификация, JWT, RBAC, RLS, FLS | jwt, rbac, rls, fls, security, permissions, roles |
| [systems/automation-engine.md](systems/automation-engine.md) | Движок автоматизации, события, правила | automation, engine, rules, events |
| [systems/core-layer.md](systems/core-layer.md) | Базовые примитивы, BaseEntity, BaseCatalog | core, entity, base, catalog, document |
| [systems/crud-pipeline.md](systems/crud-pipeline.md) | Generic CRUD pipeline, обработка запросов | crud, generic, pipeline, factory, handler |
| [systems/command-palette.md](systems/command-palette.md) | Command Palette (Ctrl+K), навигация, калькулятор, глобальный поиск по данным | command palette, ctrl+k, search, calculator, actions, global search, data search, поля поиска, RLS |
| [systems/configuration-layers.md](systems/configuration-layers.md) | Слои приложения: платформа, базовая конфигурация, надстройка; стек, версии, импорты, миграции | layers, base configuration, add-on, addon, надстройка, базовая конфигурация, trade, automotive, автобизнес |
| [systems/crypto-processing.md](systems/crypto-processing.md) | Приём платежей, учёт, свипы, вывод, AML и границы подписания | crypto, watcher, invoice, custody, receipt, settlement, sweep, withdrawal, AML, Vault, webhook |
| [systems/dashboard-widgets.md](systems/dashboard-widgets.md) | Дашборды, виджеты, layout пользователя | dashboard, widgets, UI, preferences |
| [systems/document-sequences.md](systems/document-sequences.md) | Последовательности документов, перепроведение закрытий, закрытие месяца и себестоимость по средней | sequence, period closing, month closing, cost, average cost, последовательность, закрытие месяца, себестоимость |
| [systems/document-statuses.md](systems/document-statuses.md) | Статусная модель документа: статусы, переходы, права на переход, история статусов | status, state machine, transitions, workflow, статусы, переходы, история статусов |
| [systems/attachments.md](systems/attachments.md) | Файлы справочников и документов: права, срок хранения, удаление, маршруты и панель «Файлы» | attachments, files, вложения, файлы, фотографии, сканы, sys_attachments, uploads |
| [systems/change-history.md](systems/change-history.md) | История изменений справочников и документов: что видно, права, окно «История» | history, audit, changes, versioning, история изменений, версионирование, кто изменил |
| [systems/domain-layer.md](systems/domain-layer.md) | Бизнес-логика, сервисы, хуки | domain, services, hooks, logic, repository |
| [equipment/architecture.md](equipment/architecture.md) | Metapus Agent и подключаемое оборудование, [план](equipment/tasks.md), [контракты v1](equipment/protocol-v1.md), [стенд E01](equipment/e01.md), [привязка и сессии E03](equipment/e03.md), [запуск агента E04](equipment/e04.md), [проверка устройства E05](equipment/e05.md), [веб-интерфейс и первый показ E06](equipment/e06.md) | оборудование, рабочие места, ККТ, агент, принтер, equipment, device, agent, e06, привязка, диагностика |
| [systems/exchange-rates.md](systems/exchange-rates.md) | Эксплуатация курсов: CoinGecko, неизменяемые наблюдения, оценка Portal и диагностика | exchange rate, rate source, currency, coingecko, rate feed, currency mapping, multiplier |
| [systems/exchange-rates-design.md](systems/exchange-rates-design.md) | Загрузчик CoinGecko, история котировок, freshness и оценка Portal | exchange rates, architecture, UX, history, asOf, freshness, manual rates, rate policy, currency pair |
| [systems/extension-api.md](systems/extension-api.md) | Плагины, кастомные расширения, модули | extensions, plugins, api, modules, custom |
| [systems/filtering.md](systems/filtering.md) | Система фильтрации, SQL-генерация, типы | filtering, filters, sql, exists, ui |
| [systems/infrastructure-layer.md](systems/infrastructure-layer.md) | Инфраструктура, PostgreSQL, HTTP сервер | infrastructure, postgres, http, gin |
| [systems/marked-deletion.md](systems/marked-deletion.md) | Удаление помеченных объектов: план по графу ссылок, цепочки, FK-страховка, транзакция | deletion mark, marked objects, delete, purge, references, find references, удаление помеченных |
| [systems/data-import.md](systems/data-import.md) | Загрузка справочников из XLSX/CSV, вставка строк документов из Excel | import, xlsx, csv, upload, загрузка, перенос данных |
| [systems/subordinate-catalogs.md](systems/subordinate-catalogs.md) | Подчинённые справочники, код в разрезе владельца, каскад пометки | owner, ownerId, subordinate catalogs, подчинённые справочники, владелец |
| [systems/multi-tenancy.md](systems/multi-tenancy.md) | Физическая изоляция Database-per-Tenant | multi-tenant, tenant, isolation, database |
| [systems/numerator.md](systems/numerator.md) | Автонумерация, генерация кодов и номеров | numerator, codes, auto-increment, numbering |
| [systems/operational-modes.md](systems/operational-modes.md) | SaaS, Self-Hosted, Dedicated режимы | saas, dedicated, self-hosted, modes, deployment |
| [systems/posting-engine.md](systems/posting-engine.md) | Движок проведения, Visitor pattern, **Debit-First Posting** | posting, engine, visitor, stock, balances, movements, debit-first, withdrawal |
| [Счета на оплату и СБП](trade/README.md#счета-на-оплату-и-сбп) · [Устройство сверки](trade/architecture.md#счёт-и-сверка-поступлений) | Печать QR, тестовый терминал, уведомления, 1CClientBankExchange, ручная сверка и защита от повторного платежа |
| [Закрывающие документы и ЭДО](trade/closing-documents.md) | СФ, УПД (статусы 1 и 2), КСФ, УКД, ПП РФ № 1137 ред. № 26 (2026), XML ФНС 5.03/5.02, неизменяемые редакции, печать комплекта, Контур.Диадок staging и эмулятор ЭДО | R04, СФ, УПД, КСФ, УКД, ЭДО, 5.03, 5.02, tax_invoice, tax_correction, closing_documents, diadoc |
| [Маркировка масел и шин](trade/marking.md) · [Приёмка](qa/trade-automotive-manual.md#d01) | Сканирование, УПД, сверка остатка и расход в СТО, ограничения кассы | D01, Data Matrix, GTIN, Честный знак, marking_trace, container_opening, marking.check |
| [Характеристики, серии и партии](trade/README.md#характеристики-серии-и-прослеживание-партий) · [Архитектура](trade/architecture.md#характеристики-серии-и-прослеживание-партий-s02) | Независимые опции `item_characteristics` и `item_series`, уникальные серийные номера, подбор партий (FEFO), прослеживание `series_trace`, цех и себестоимость по характеристикам | S02, характеристики, серии, партии, серийные номера, item_characteristic, item_series, series_trace, FEFO, прослеживание |
| [Касса и сверка](trade/README.md#облачная-касса-и-сверка) · [Исполнение](trade/architecture.md#фискализация-и-эквайринг) | Тестовые облачные подключения, восстановление исходного чека, права, возврат | РМК, R02, ККТ, эквайринг, CloudKassir, ЮKassa |
| [trade/roadmap.md](trade/roadmap.md) | Единый план разработки торговли и автосервиса, зависимости задач и приёмка | trade, automotive, план, этапы, СТО, roadmap |
| [Обращения клиентов](trade/README.md#обращения-клиентов) | [Команды, история и повторы](trade/architecture.md#обращения-клиентов), [доступ в магазине и СТО](automotive/architecture.md#обращения-клиентов) | customer_events, очередь, ответственный, контакты, согласия, messageId |
| [Досье клиента и автомобиля](automotive/README.md#досье-клиента-и-переход-в-заявку) · [Архитектура](automotive/architecture.md#досье-клиента-и-переход-в-заявку) | Переход из обращения в заявку, двусторонний поиск по VIN и госномеру, доверенные лица, документы, оборудование, следующее ТО и защита данных при смене владельца | client_dossier, досье клиента, досье автомобиля, доверенные лица, оборудование, следующее ТО, смена собственника |
| [Рабочее место исполнителя](trade/README.md#рабочее-место-исполнителя) | [Учёт времени и сдельного начисления](trade/architecture.md#учёт-времени-и-сдельного-начисления), [рабочее место механика](automotive/README.md#рабочее-место-механика) | work_execution, trade-piecework, пауза, простой, выработка, план и факт |
| [trade/architecture.md](trade/architecture.md) | [Закупочные цены и курс](trade/architecture.md#закупочные-цены-и-курс), расчётные виды цен, заказ-наряд, обеспечение, НЗП, [перемещение денег и возраст долгов](trade/architecture.md#перемещение-денег-и-возраст-долгов). [Состав базы](trade/README.md) | trade, supplier_prices, supplier_order, price_type, work_order, цех, себестоимость, money_transfer, перемещение денег, debt_aging, возраст долгов |
| [automotive/architecture.md](automotive/architecture.md) | Автомагазин и СТО, границы надстройки, опции, приёмка и ремонт. [Состав надстройки](automotive/README.md) | automotive, автомобиль, VIN, ремонт, осмотр, запись |
| [automotive/README.md](automotive/README.md#запись-в-сервис) · [Архитектура](automotive/architecture.md#запись-в-сервис) | Запись по телефону, из заявки, наряда или ячейки, [подбор команды на несколько смен](automotive/README.md#автоподбор-и-подтверждение), перенос, приёмка и [монитор цеха](automotive/README.md#монитор-цеха) | service_appointments, запись в сервис, посты, механики, оборудование, специализация, норматив, отмена, неявка, перенос, приёмка, простои, обеспеченность |
| [Напоминания и аналитика автосервиса](automotive/README.md#напоминания-и-аналитика-автосервиса) · [Архитектура](automotive/architecture.md#напоминания-и-аналитика-автосервиса) | Напоминания о визите, ТО и отложенных работах с контролем согласий и SMTP-воркером, пять СКД-отчётов (конверсия, повторные и потерянные клиенты, отказы, время в состояниях) и настраиваемый порог потери | service_reminders, automotive_reminders, напоминания, ТО, отложенные работы, конверсия, повторные клиенты, потерянные клиенты, lostClientDays, причины отказов, время в состояниях |
| [automotive/README.md](automotive/README.md#кроссы-и-применяемость) | Направленные замены, проверка применяемости, шаблоны и права импорта | кроссы, аналог, артикул, бренд, комплектация, part_crosses, part_fitments, part_lookup, load_part_rules |
| [automotive/README.md](automotive/README.md#подбор-автозапчастей) · [API и расчёт](automotive/architecture.md#подбор-и-корзина) | Подбор из заказа по VIN и артикулу, остатки и предложения, корзина, создание карточки, матрица наценок и защита маржи | part_pick, part_markups, OrderSearch, IssueCheck, LinePrices, закупка, продажа, аналог |
| [automotive/README.md](automotive/README.md#стол-заказов) · [Архитектура](automotive/architecture.md#стол-заказов-и-выдача) | Стол заказов: история строки, внешний номер, срок, отказ с причиной, замена, перезаказ, автоготовность, уведомления, зоны хранения, этикетка заказа и подбор при выдаче | order_desk, order_line_statuses, ReceiptPosted, IssueDrafts, стол заказов, зоны хранения, этикетка заказа |
| [automotive/price-lists.md](automotive/price-lists.md) | Загрузка прайсов поставщиков: бренды и синонимы, предложения, проверка цен, файл в обработке | прайс, price list, supplier offers, part brand, бренд, синоним, предложения поставщиков |
| [systems/printing-system.md](systems/printing-system.md) | Печатные формы, шаблоны HTML/PDF | printing, templates, pdf, gohtml, export |
| [systems/realtime-notifications.md](systems/realtime-notifications.md) | Push-уведомления, WebSockets | realtime, websockets, notifications, sse, push |
| [systems/related-documents.md](systems/related-documents.md) | Дерево подчиненности, превью карточек, context menu, API-контракт | related, documents, tree, links, subordination, preview, hover card, context menu, basis_id, FK-references |
| [systems/reporting-system.md](systems/reporting-system.md) | Query Engine, сборка отчетов, СКД | reporting, query engine, xlsx, variants |
| [systems/resource-calendar.md](systems/resource-calendar.md) | Платформенный компонент календаря ресурсов: масштаб, ориентация, легенда, перенос/ресайз, клавиатура и откат | resource calendar, schedule, timeline, drag, resize, keyboard, legend, календарь ресурсов |
| [systems/settings-system.md](systems/settings-system.md) | Системные и пользовательские настройки | settings, configuration, ui, metadata |
| [systems/smart-data-entry.md](systems/smart-data-entry.md) | Утилиты навигации по полям таблицы и ReferenceField.autoAdvance; границы реализации | smart entry, autofill, ux, focus, cascade |
| [systems/transactions.md](systems/transactions.md) | Управление транзакциями, блокировки | transactions, lock, pessimistic, optimistic, txmanager |

## 3. Рецепты (How-To)
Пошаговые инструкции для частых задач.

| Файл | Описание | Ключевые слова |
|------|----------|----------------|
| [howto/new-document.md](howto/new-document.md) | Инструкция по добавлению нового документа | new, document, migration, posting, validation, M15 |
| [howto/new-entity.md](howto/new-entity.md) | Инструкция по добавлению справочника/документа | new, entity, catalog, document, tutorial |
| [operations/integration-accounts.md](operations/integration-accounts.md) | Настройка tenant-аккаунтов/пулов, перенос RPC/CoinGecko, dry-run и controlled rollout | integrations, credentials, alchemy, quota, import, polling |

## 4. Справочник (Reference)
Таблицы, API, строгие правила.

| Файл | Описание | Ключевые слова |
|------|----------|----------------|
| [METADATA.md](METADATA.md) | Структура метаданных в терминах 1С: справочники, документы, реквизиты, табличные части, регистры, перечисления, отчёты и обработки | метаданные, 1С, конфигурация, справочники, документы, реквизиты, регистры, обработки |
| [reference/document-register-matrix.md](reference/document-register-matrix.md) | Матрица движений всех реализованных документов и краткий справочник назначения; отличия поступлений, пополнений кошельков и платформы | документы, движения, регистры, пополнение, невыясненные, свип, вывод, комиссии, корректировки |
| [reference/development-rules.md](reference/development-rules.md) | Строгие архитектурные правила и запреты, **CWE-209**, привязка ID документа | rules, development, invariants, limits, cwe-209, error messages, security, document id |
| [Руководство по фронтенду](../frontend/docs/frontend-guidelines.md) | Правила фронтенда, Next.js, shadcn/ui | frontend, guidelines, next.js, shadcn, react |
| [reference/keyboard-shortcuts.md](reference/keyboard-shortcuts.md) | Глобальные горячие клавиши, useShortcut | shortcuts, keyboard, hotkeys, bindings |
| [reference/json-contracts.md](reference/json-contracts.md) | Профили JSON v2, строгий HTTP, PostgreSQL codecs, byte-stable legacy protocols | json, encoding/json/v2, pgx, gin, canonical, omitzero, hmac, fingerprint |
| [reference/crypto-canonical-contracts.md](reference/crypto-canonical-contracts.md) | Канонические декодеры, стабильные evidence/signing schemas, AML coverage, owner-based funding и границы восстановления | crypto, canonical, decoder, evidence, fingerprint, AML, coverage, funding, custody, recovery |
| [reference/merchant-public-api.md](reference/merchant-public-api.md) | Публичная API-документация для мерчантов: инвойсы, payment page, постоянные адреса, webhooks, ошибки | merchant api, public api, invoices, payment page, webhook, api key, scopes, crypto payments, address |
| [reference/naming-conventions.md](reference/naming-conventions.md) | Стандарты именования (БД, Go, API) | naming, conventions, database, api, snake_case |

## 5. Мета-документация
Правила работы с проектом и документацией.

| Файл | Описание | Ключевые слова |
|------|----------|----------------|
| [meta/00-doc-standard.md](meta/00-doc-standard.md) | Стандарт написания документации | документация, стандарт, шаблон, стиль |

## 6. Криптовалютный контур

Архитектура, безопасность, развёртывание и проверка crypto processing.

| Файл | Описание | Ключевые слова |
|------|----------|----------------|
| [crypto/crypto-processing-architecture.md](crypto/crypto-processing-architecture.md) | Фактическая архитектура приёма, свипов, withdrawal, treasury, сетевых криптоопераций, Vault и reconciliation | crypto, tron, evm, family, adapter, payment, sweep, withdrawal, treasury, crypto network operation, wallet activation, vault, reconciliation |
| [crypto/crypto-adjustment-v2-design.md](crypto/crypto-adjustment-v2-design.md) | CryptoAdjustment: сторно распределения, корректировка кошелька и согласование | crypto, adjustment, сторно, кошелёк, согласование |
| [crypto/crypto-inbound-provider-accounting-design.md](crypto/crypto-inbound-provider-accounting-design.md) | Признание и распределение custody receipt, невыясненные суммы, возврат, reorg и расчёты с ресурсным провайдером | crypto, accounting, receipt, custody, suspense, unidentified, treasury, refund, provider, iTRX, energy, reorg |
| [howto/add-blockchain-network.md](howto/add-blockchain-network.md) | Алгоритм добавления сети и первого chain family на примере Ethereum/EVM, extension points и production gates | crypto, ethereum, evm, blockchain network, driver, adapter, vault, finality, nonce |
| [howto/add-resource-provider.md](howto/add-resource-provider.md) | Добавление вендора аренды ресурсов (iTRX, TronSave, …) через adapter registry, без копирования FSM | crypto, itrx, energy, resource provider, adapter, failover |
| [howto/add-rpc-provider.md](howto/add-rpc-provider.md) | Добавление RPC-провайдера через чистые provider contracts и HTTP registry; границы конфигурации, квот и проверки подключения | rpc, provider, registry, clean architecture, credentials, topology |
| [crypto/crypto-environment-setup.md](crypto/crypto-environment-setup.md) | Развёртывание PostgreSQL, Vault, tenant, server, worker и frontend с нуля | crypto setup, nile, postgres, vault, worker, mfa |
| [crypto/crypto-processing-test-scenarios.md](crypto/crypto-processing-test-scenarios.md) | Пошаговые E2E, негативные и финансовые проверки всех механизмов | crypto qa, e2e, invoice, confirmations, sweep, withdrawal, reconciliation |
| [crypto/wallet-address-reuse.md](crypto/wallet-address-reuse.md) | Реализованные cooldown, история аллокаций, durable inbox, атрибуция поздних платежей и lease-only watcher-lag gate | crypto, wallet pool, cooldown, address reuse, late payment, attribution |
| [operations/crypto-aml-testnet-emulator.md](operations/crypto-aml-testnet-emulator.md) | Случайные воспроизводимые AML-ответы Nile/Sepolia, отдельный testnet provider, control-plane setup без API-ключей и paid calls | crypto, AML, emulator, testnet, nile, sepolia, seed |
| [operations/crypto-aml-testnet-bootstrap.md](operations/crypto-aml-testnet-bootstrap.md) | Однократный импорт старых testnet остатков в low, manifests, reconciliation evidence и сохранение financial ledger | crypto, AML, bootstrap, opening inventory, testnet, migration, low |
| [crypto/aml-kyt-architecture.md](crypto/aml-kyt-architecture.md) | Изоляция мерчантов, проверка происхождения и маршрутизация по риску | AML, KYT, owner, risk, batch, high, unknown |
| [operations/crypto-aml-runtime.md](operations/crypto-aml-runtime.md) | Getblock.net jobs, pinned mappings, локальный бюджет paid submit и ограничения включения | crypto, AML, KYT, getblock.net, package, submit, poll, quota |
| [operations/crypto-aml-risk-projection.md](operations/crypto-aml-risk-projection.md) | Verified intake, полнота inventory, rescreen, late high, проекция wallet/token и risk events | crypto, AML, coverage, baseline, projection, rescreen, risk, webhook |
| [operations/crypto-deposit-address-rotation.md](operations/crypto-deposit-address-rotation.md) | AML в списке депозитных адресов, атомарная ротация, неизменяемая история, late intake без автозачисления и обновление схемы | crypto, deposit, address, rotation, AML, retired, webhook |
| [operations/crypto-aml-risk-balances.md](operations/crypto-aml-risk-balances.md) | Portal net balance по риску, согласованный snapshot, debit-first commitments, fee/source attribution и ограничения read model | crypto, AML, balance, risk, net, fee, reservations, portal |
| [operations/crypto-aml-inventory-allocations.md](operations/crypto-aml-inventory-allocations.md) | Durable net/fee partitions, план частичного свипа до подписи, применение chain/ledger evidence и recovery очереди | crypto, AML, inventory, principal, fee, allocation, sweep, reserve, recovery |
| [operations/crypto-aml-preflight.md](operations/crypto-aml-preflight.md) | Read-only AML configuration preflight, compatibility contract обоих signer plugins и blockers перед переключением | crypto, AML, preflight, signer, version skew, rollout |
| [operations/crypto-aml-merchant-pools.md](operations/crypto-aml-merchant-pools.md) | Автопополнение merchant pools, finite budgets, durable intents, control-plane consumer и baseline-gated intake/rotation | crypto, AML, merchant pool, watermarks, queue, preflight, baseline, provisioning |
| [operations/crypto-aml-batches.md](operations/crypto-aml-batches.md) | Batch intake/capacity, gross/age limits, execution hold и trusted merchant wallet provisioning через отдельный control plane | crypto, AML, batch, capacity, collector, provisioning, custody, enrollment |
| [operations/crypto-aml-resources.md](operations/crypto-aml-resources.md) | Operating gas capital отдельно от merchant net/fee, native funding/fee budgets, final cost/revert accounting и удержание unknown outcome | crypto, AML, native, gas, resource, funding, fee, reserve |
| [operations/crypto-merchant-custody.md](operations/crypto-merchant-custody.md) | Изоляция principal, immutable owner, независимый Vault registry и переключение custody policy | crypto, merchant custody, owner, allocation, gas, funding, vault, isolation |
| [operations/crypto-wallet-pool.md](operations/crypto-wallet-pool.md) | Автопополнение wallet pool, activation budget и CNO lifecycle | wallet pool, provisioning, activation, crypto network operation, budget, capacity |
| [operations/worker-reliability.md](operations/worker-reliability.md) | Аренды и fencing Outbox/webhook/cron, восстановление после сбоев, оповещения о паниках и перезапусках, обновление tenant DB | worker, outbox, lease, fencing, cron, catch-up, recovery, upgrade, panic, alert, prometheus, loki |
| [operations/crypto-nile-acceptance.md](operations/crypto-nile-acceptance.md) | Повторяемая приёмка TRON на Nile для конкретной сборки | TRON, Nile, QA, preflight, failover, restart, reconciliation |
| [operations/crypto-mainnet-go-no-go.md](operations/crypto-mainnet-go-no-go.md) | Критерии допуска Mainnet canary | TRON, Mainnet, rollout, canary, acceptance |
| [operations/merchant-webhooks-production-readiness.md](operations/merchant-webhooks-production-readiness.md) | Conformance, SLO, chaos, kill switch и Mainnet canary для merchant invoice webhooks | merchant api, webhook, delivery, reconciliation, nile, sepolia, canary, production gate |
| [operations/deployment-guide.md](operations/deployment-guide.md) | Точка входа: выбор local, публичного Nile или production-контура и правила версии кода | deployment, compose, version, local, test, production |
| [operations/public-nile-deployment.md](operations/public-nile-deployment.md) | Cross-platform runbook публичного disposable TRON Nile / Ethereum Sepolia стенда | nile, public test, docker compose, tls, vault, e2e |
| [operations/production-deployment.md](operations/production-deployment.md) | Production-инварианты, rollout/rollback, backup/restore, мониторинг и Mainnet gate | production, rollout, rollback, backup, restore, dr, mainnet |
| [operations/vault-tron-production.md](operations/vault-tron-production.md) | Production-контур Vault Proxy, AppRole, Transit, TRON plugin, rotation и внешний Vault | vault, proxy, approle, transit, tron, signing, secret zero, rotation, raft |
| [operations/local-vault-recovery.md](operations/local-vault-recovery.md) | Восстановление существующего локального тестового стенда после выключения компьютера: unseal, новый wrapped SecretID, Proxy и проверка входа | vault, recovery, restart, sealed, approle, login, powershell |
| [operations/rpc-ingestion.md](operations/rpc-ingestion.md) | RPC routing, bounded EVM prefetch, atomic checkpoint и read-only ingestion preflight | rpc, ingestion, sepolia, watcher, lag, circuit, preflight |
| [operations/vault-evm-sepolia.md](operations/vault-evm-sepolia.md) | Отдельный EVM Vault mount, Sepolia custody, tenant seed, sweep allowlist, preflight и rollout | vault, evm, ethereum, sepolia, custody, pyusd, signing, preflight |
| [operations/p001-owner-and-audit.md](operations/p001-owner-and-audit.md) | Домены D_owner и D_audit: страницы passkey, узкая роль управления, audit device, алертер | p001, passkey, webauthn, audit, alerter, worm, owner |
| [operations/p001-drills.md](operations/p001-drills.md) | Учения P001: restore и сверка, потеря телефона, смена согласующего, компрометация PS, ослабляющий бандл, плановые работы | p001, drills, restore, reconcile, passkey, standby |

---

## Связанные документы
- [meta/00-doc-standard.md](meta/00-doc-standard.md) — правила, по которым написан этот навигатор и все остальные файлы
