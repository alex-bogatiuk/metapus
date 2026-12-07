# Задача 016, проектирование, раунд 1

Оцени черновик спецификации `.agents/consensus/tasks/016-contract-price-type/spec.md`. Задача — вид цен продажи в договоре (справочник платформы) и его подстановка в новый заказ покупателя раньше основного вида цен. Это вторая часть видов цен; первая — срез 015 (`.agents/consensus/tasks/015-price-types/spec.md`, уже в `main`, коммит 3b4a7a32). База `trade` впервые расширяет справочник платформы механизмом `registry.Extend`, которым до сих пор пользовалась надстройка.

Контекст. Стадия MVP: клиентов нет, совместимость не держим, миграции базы правятся в файлах-владельцах (`.agents/rules/GLOBAL.md` §0).

Прочитай:
- спецификацию и решения 015: `.agents/consensus/tasks/015-price-types/spec.md`, `design-discussion.md`, `review-r1.md`;
- механизм расширения: `internal/infrastructure/http/v1/auto_extension.go` (комментарий пакета, `Extend`, `RegisterExtension`, `checkExtensionTargets`, `installHooks`), `pkg/sdk/registry/registry.go`, `cmd/scaffold/extension_integration_test.go` (`TestPlatformCatalogExtensionIsServedWithTheCatalog`), `docs/systems/configuration-layers.md` (этап B), `internal/infrastructure/http/contracts/routes.go`, `frontend/lib/http-contracts.ts`;
- договор платформы: `internal/domain/catalogs/contract/`, `internal/platformcontent/catalogs.go` (`contractRegistration`), `internal/configuration/configuration.go` (порядок регистрации платформы и конфигурации);
- SDK: `pkg/sdk/sdk.go`, `docs/sdk/CHANGELOG.md`, `docs/sdk/README.md`, `internal/architecture/sdk_boundary_test.go` (`TestSDKIsAFacade`), `configuration_storage_test.go`;
- код 015: `configurations/trade/domain/catalogs/price_type/model.go`, `infrastructure/storage/postgres/price_type_repo/repo.go`, `domain/documents/customer_order/state.go`, `content/register.go`, `content/settlement_parties.go`, `db/configuration/trade/00001_trade_catalogs.sql`;
- `.agents/skills/metapus-architecture/SKILL.md` или скилл `metapus-architecture`.

Оцени:
1. Допустимо ли архитектурно, что базовая конфигурация расширяет справочник платформы механизмом надстройки (имя владельца, таблица `cat_contracts__trade`, будущее расширение договора надстройкой `automotive`, конфигурации без `trade`). Работает ли механизм с договором платформы целиком: собственный сервис договора, `OnWrite`, FLS, импорт, фильтры, контракты HTTP из слоя базы для маршрута платформы.
2. Предметную модель против УНФ, УТ и ERPNext: вид цен у договора, только у договора с покупателем, проверка валюты договора, порядок «договор → основной», подстановка только при создании.
3. Алиас договора в `pkg/sdk` (имя и место пакета, версия SDK) и мажорную версию базы `4.0.0` из-за нового метода в `price_type.Reader`. Нет ли решения без ломающего изменения.
4. Полноту раздела «Сквозные механизмы платформы» и гонки (смена валюты вида цен против записи договора; смена валюты договора).
5. Критерии приёмки: докажут ли тесты утверждения во всех состояниях; чего не хватает.

Отвечай по схеме `design-verdict.json`. Возражения нумеруй N1, N2, ….
