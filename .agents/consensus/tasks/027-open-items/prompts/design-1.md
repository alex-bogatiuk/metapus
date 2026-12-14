Ты — архитектор ERP в регламенте «Консенсус двух архитекторов». Оцени черновик спецификации среза базовой конфигурации «Торговля и сервис» `.agents/consensus/tasks/027-open-items/spec.md`: открытые позиции (долги по документам, авансы, авансы под заказ), расшифровка платежа, зачёт аванса в накладных, срок оплаты, ввод оплаты на основании.

Контекст решений прошлых срезов: `.agents/consensus/tasks/004-trade-settlements/spec.md` (решение N7: сводные регистры по договору постоянны, открытые позиции — отдельными регистрами) и `.agents/consensus/tasks/025-trade-money/spec.md` (денежные документы, таблица операций, возвраты).

Прочитай код:
- `configurations/trade/domain/payments/{payments.go,movements.go}`;
- `configurations/trade/domain/documents/{cash_receipt,goods_issue,goods_receipt,customer_order}/model.go`, `goods_issue/basis.go`;
- `configurations/trade/domain/registers/customer_settlements/movement.go`;
- `configurations/trade/content/{money.go,settlement_parties.go,register.go}`;
- `configurations/trade/domain/settlement_parties/parties.go`;
- `internal/domain/registers/accumulation/{schema.go,register.go,control.go}` (измерения, `NonNegative`, контроль);
- `internal/domain/document_service.go` (`Create`, `Update`, `Post`, `PostAndSave`, `UpdateAndRepost`: какие хуки где вызываются);
- `internal/core/entity/typed_ref.go`, `internal/metadata/inspector.go` (почему составная ссылка не подходит);
- `db/configuration/trade/*.sql`.

Документы: `docs/trade/README.md` (разделы «Взаиморасчёты», «Деньги»), `docs/systems/posting-engine.md`, `docs/systems/transactions.md`, `docs/systems/marked-deletion.md`, `docs/systems/related-documents.md`.

Оцени по схеме design-verdict:
- верна ли модель учёта с точки зрения ERP (1С:УНФ «Расшифровка платежа» и «Предоплата», 1С:ERP «Расчёты по срокам», ERPNext Payment Ledger): четыре регистра, долг без документа, авансы под заказ, инвариант со сводными регистрами;
- верны ли правила автозаполнения (порядок FIFO, когда заполняется, учёт собственных движений), не сломает ли оно пользователя;
- детерминированы ли движения, что ловит контроль остатков при проведении, отмене и перепроведении, нет ли дыры, где позиции и сводный регистр разойдутся;
- верен ли ввод на основании, особенно сумма по заказу;
- полон ли раздел сквозных механизмов (FLS, удаление помеченных, контракты, конкурентность);
- доказывают ли тесты критериев то, что заявлено, во всех состояниях.

Каждое возражение — с файлом и строкой. Факты, которые ты не можешь проверить запуском, помечай как гипотезу. Lead проверит их опытом.
