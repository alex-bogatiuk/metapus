# Задача 011, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/011-addon-movements/spec.md`. Задача — движения надстройки к документам базы: надстройка объявляет источник движений к документу базы и двигает свои регистры при его проведении (этап B плана, `docs/automotive/architecture.md`, раздел 7).

Контекст. Стадия MVP: клиентов нет, слоёв совместимости не делаем (`.agents/rules/GLOBAL.md` §0). Правило слоёв: надстройка меняет поведение базы только в точках, которые база объявила (`docs/systems/configuration-layers.md`).

Прочитай:
- `docs/systems/configuration-layers.md` (этап B, срезы 1–5), `docs/systems/posting-engine.md` (декларативные регистры, контроль остатков), `docs/automotive/architecture.md`;
- `internal/domain/registers/accumulation/movements.go`, `control.go`, `register.go`; `internal/domain/registers/information/register.go`; `internal/domain/posting/engine.go`, `visitor.go`;
- `internal/infrastructure/http/v1/auto_extension.go`, `auto_part_extension.go`, `auto_added_part.go`, `factory_registry.go`, `routes_documents.go`; `internal/configuration/stack.go` и где вызывается `Compose`;
- `pkg/sdk/registry`, `pkg/sdk/registers`;
- «Автобизнес»: `configurations/automotive/content/register.go`, `configurations/automotive/domain/documents/customer_order_automotive/`, `db/configuration/automotive/`, `configurations/automotive/content/customer_order_integration_test.go` (`serveTradeDocuments`);
- база: `configurations/trade/domain/documents/customer_order/model.go` (`RegisterMovements`), регистры `configurations/trade/domain/registers/`.

Оцени:
1. Модель: источник движений надстройки к документу базы как функция `fn(ctx, doc, out)`, вызываемая после `RegisterMovements` документа. Нет ли пути проведения, где источник не вызывается (проведение при записи, перепроведение, пакетное проведение, проведение из воркера или автоматизаций, `month_closing`, контроль остатков).
2. Правило «только свои регистры» и способ его проверки через слой реестра. Достаточно ли проверки при проведении, нужна ли статическая.
3. Сбор один раз при установке регистров обоих видов; общий порядок блокировок базы и надстройки.
4. Данные надстройки (`Extension.Of`, `AddedPart.Of`, `OfLine`) на документе в момент проведения: всегда ли они прочитаны (простое проведение сохранённого документа, пакетное проведение, проведение по фильтру).
5. Первый потребитель — регистр рекомендаций по автомобилю: модель предметной области (УНФ, автосервисы), измерения, когда двигается.
6. Критерии приёмки: докажут ли тесты утверждения, не пропущены ли состояния.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, …
