# Система печатных форм (Printing System)

> **TL;DR:** Code is Metadata. Печатные формы объявляет регистрация документа, а рендерятся они `.gohtml`-шаблонами платформы. Декларативный документ получает печать вызовом `AutoDocument.Print(build, forms...)`, документ со своим handler — capability `printForms`, `v1.PrintFormsProvider` и методы `Print`/`ListPrintForms`. Печать есть у `crypto_invoice`, у заказ-наряда, расходной накладной и других документов «Торговли». Администратор тенанта может заменить страницу формы [своим шаблоном](#7-свой-шаблон-тенанта).

> **Тип:** Concept
> **Аудитория:** Developer

---

## 1. Архитектура: Code is Metadata

Встроенные печатные формы не хранятся в базе данных. Регистрация документа возвращает их из `PrintForms()`, а роутер при старте собирает их в реестр (`internal/domain/printing/registry.go`) под ключом определения документа. Платформа сама форм не регистрирует. Это даёт строгую типизацию, версионирование через Git и защищает от поломок при миграциях БД.

### Определение формы
Каждая форма (`PrintFormDef`) привязывается к ключу документа и имеет:
- идентификатор (`"standard"` для `crypto_invoice`; пустой `format` выбирает первую форму);
- имя файла шаблона (обычно `printing.TableTemplate` = `table.gohtml`: заголовок и `PrintData.Table`);
- размер бумаги (`A4`, `A5`);
- категорию (`standard` — системная, `custom` — добавленная интегратором).

### Колонки таблицы

`PrintTable.Columns` — список `printing.PrintColumn`: заголовок `Label` и признак `Number`. Количество, цену и сумму отмечайте `Number: true`: они прижаты вправо и не переносятся. Остальное — текст, он остаётся слева. HTML, PDF и DOCX выравнивают одинаково. Под линией подписи `HorizontalSignatures` печатает «подпись / ФИО».

Для регламентированных многоколоночных форм (например, СФ, УПД, КСФ и УКД) в SDK `21.4.0` доступны:
- `PrintFormDef.Landscape` и `PrintTable.Landscape` — альбомная ориентация `A4 landscape` (включая `PDFOptions.Landscape`);
- `PrintTable.Compact` и `PrintTable.ColumnNumbers` — плотная таблица с повторяющейся шапкой и строкой номеров граф;
- `PrintTable.Badge`, `PrintTableRow.Emphasis`, `PrintTable.ExtraSignatures` и `PrintTable.Footnotes` — бейдж статуса, выделенные итоговые строки, дополнительные блоки подписей и примечания в HTML, PDF и DOCX;
- `render.Pack(title, items...)` — склейка нескольких подготовленных форм в единый HTML-комплект с разрывами страниц (`pack.gohtml`) и строгим `PrintCSP`.

### Рисунки и фотографии

`PrintTable.Figures` — рисунки по ширине страницы перед подписями, например схема. `PrintTable.Photos` — фотографии по две в ряд после подписей, под заголовком `PhotosTitle`. HTML, PDF и DOCX показывают их одинаково.

Приложенную фотографию готовит `render.Photo` из `pkg/sdk/printing/render`: поворачивает по EXIF, уменьшает и сжимает до заданного объёма. Исходный файл не меняется. Картинки встраиваются в страницу, поэтому объём всех картинок формы держите в пределах `render.MaxPagePictures`: страница целиком должна уместиться в 4 МиБ, которые принимает сервис PDF. Файл, который не удалось прочитать как картинку, возвращает `ErrPicture`. Назовите его в форме, а не пропускайте молча.

## 2. Подключение к документу

Декларативный документ (`registry.Document`) подключает печать одной строкой: `.Print(builder, form...)`. Первую форму платформа выбирает по умолчанию. Повторный вызов добавляет формы со своим заполнением. Например, у [заказ-наряда](../../configurations/trade/content/work_orders.go) акт проверяет завершение работ при печати и при предварительном просмотре шаблона на документе. Так подключены формы «Торговли» (`configurations/trade/infrastructure/printforms`). Документ со своим handler подключает печать по таблице.

| Шаг | Где |
|---|---|
| Capability `PrintForms: true` | `DocumentCapabilities()` регистрации, например `configurations/crypto/content/entity_contracts.go`. Флаг включает маршруты `GET /print-forms`, `GET /:id/print`, их HTTP-контракты и `capabilities.printForms` в метаданных |
| Формы | `PrintForms() []printing.PrintFormDef` регистрации (`v1.PrintFormsProvider`), например `CryptoInvoiceRegistration` → `cryptohandlers.CryptoInvoicePrintForms()` |
| Handler | Поле `*DocumentPrintHandler[T]` и методы `Print`, `ListPrintForms`, делегирующие ему (`cryptohandlers/crypto_invoice.go`). Зависимости — `DocumentDeps.PrintRegistry/PrintRenderer/PDFRenderer` |
| Данные формы | `BuildPrintData(ctx, doc, policy)` возвращает `PrintData.Table` (`cryptohandlers/crypto_invoice_print.go`) |
| Шаблон | `printing.TableTemplate` подходит большинству документов; свой шаблон нужен только для другой вёрстки |

Оба маршрута требуют `<permission>:read`. Если флаг объявлен без методов handler, тест `configurations/crypto/content/http_contract_entities_test.go` найдёт расхождение маршрутов и контрактов.

### Формы надстройки

Надстройка получает `registry.DocumentOutputs[T](reg, option)` для декларативного документа базы. Каждый вызов `Print(builder, form)` добавляет форму с уникальным именем. Основная форма базы сохраняется. При отключении опции форма пропадает из меню, прямой вызов возвращает 404. При подготовке данных применяются права на поля базы и расширений.

Для отдельного задания по номеру документа [автосервис](../../configurations/automotive/content/service_desk.go) вызывает `ReadForProcessing(ctx, key, id, lock)` внутри команды разрешённой обработки. Метод проверяет ключ обработки, опцию, доступ к записи и полям. Право на обработку может быть выдано отдельно от права открыть документ. Поэтому обработка явно отбирает разрешённые для её аудитории данные. Блокировку используют при записи результата внутри транзакции. Изменить документ базы из обработки можно через `UpdateForProcessing`: он блокирует документ и записывает его с хуками и правами формы, проведённый документ перепроводит.

## 3. Безопасность данных

- **RLS/CEL:** документ читается через `DocumentService.GetByID`, как в `GET /:id`.
- **FLS документа:** построитель получает `security.ProjectForRead(doc, policy)` и саму политику. Скрытое поле в проекции равно нулю, поэтому построитель проверяет `policy.IsFieldAllowed(<db column>)` и выводит «скрыто», а не `0`.
- **Связанные сущности** (мерчант, токен, сеть, кошелёк) читаются только через `readaccess.Service`: проверяются право чтения, RLS, CEL-правила и FLS целевой сущности. Запрещённая ссылка показывается как «скрыто» и не прерывает форму. Без `readaccess` в контексте печать возвращает `403`.
- **Суммы crypto:** `printing.FormatRawUnits` переводит `RawAmount` по `decimalPlaces` токена точно, без float. Если масштаб токена недоступен, печатаются сырые единицы с пометкой «мин. ед.» — масштаб не угадывается.
- **Шаблоны** — `html/template`: значения экранируются; активного содержимого (`onclick`, скриптов) в формах нет.
- **Политика страницы.** Каждая печатная страница начинается с `Content-Security-Policy` в своём `<head>` (`printing.PrintCSP`): без сети, скриптов, фреймов и форм, стили и изображения только встроенные. Политика внутри документа действует и в `srcdoc`-фрейме кнопки печати и предпросмотра, куда заголовок ответа не доходит. HTML-ответ печати несёт ту же политику заголовком с `sandbox`.

## 4. Форматы вывода

1. **HTML** (`output=html`, по умолчанию): самодостаточная страница. Фронтенд вставляет её в sandbox-`iframe` без `allow-scripts` и вызывает печать.
2. **PDF:** HTML передаётся через domain-порт `PDFRenderer` внутреннему сервису с Chromium (`PDF_RENDERER_URL`). Основной server остаётся distroless. Sandbox, ограничения и smoke-test описаны в [руководстве renderer](../../deployments/pdf-renderer/README.md). Недоступный сервис даёт `503 PDF_RENDERER_UNAVAILABLE`; HTML и DOCX работают независимо.
3. **DOCX:** `godocx` строит документ из той же `PrintData.Table` (`internal/infrastructure/printing/docx_renderer.go`), поэтому содержимое совпадает с HTML.

## 5. Формы документов

### `crypto_invoice`

- **Заголовок:** «Инвойс», «№ <номер> от <дата>».
- **Реквизиты:** мерчант, статус (подпись из `metadata.EnumLabel`), сеть, токен, адрес для оплаты, срок действия, требуемые подтверждения. Если заданы — номер заказа, внешний ID, описание, моменты оплаты, подтверждения, завершения и отзыва (UTC).
- **Таблица:** получено, подтверждено, зачислено, переплата (если она положительна или скрыта).
- **Итог:** «Сумма к оплате» = ожидаемая сумма.

### Расходная накладная и заказ покупателя

Заголовок — название формы и «№ <номер> от <дата>»; дата — день документа в часовом поясе тенанта (`postgres.TenantLocation`). Реквизиты: организация, покупатель, склад, договор, плательщик (если задан). Таблица: №, номенклатура, количество (без лишних нулей), цена, сумма. Итог — сумма строк с проверкой переполнения и кодом валюты; суммы точные, по знакам после запятой валюты (`postgres.CurrencyUnits`). Подписи: «Отпустил» и «Получил» у накладной, «Менеджер» и «Покупатель» у заказа. Поля, которые читателю не видны, и ссылки, которые он не может прочитать через `readaccess`, печатаются как «скрыто».

### Этикетки и ценники

Этикетки печатает не документ, а [обработка](../METADATA.md#обработки): её команда только с `Preview` возвращает страницу в `Result.Page`.

- **Данные.** `printing.Labels` содержит формат и список `printing.Label`: название, строки, цену, подпись и число экземпляров. Значения уже отформатированы и проверены на доступ, как в `PrintTable`.
- **Форматы.** `printing.LabelRoll` — 58 × 40 мм, одна этикетка на страницу принтера этикеток. `printing.LabelSheet` — 63 × 39 мм, 21 штука на листе A4 с линиями реза. Свой формат задаёт `printing.LabelFormat`.
- **Страница.** `render.Labels(labels)` строит её шаблоном `labels.gohtml` с той же политикой безопасности, что у печатных форм. За один раз печатается не больше `printing.MaxLabels` (1000) этикеток.

В «Торговле» так устроена обработка «Печать ценников и этикеток» (`print_labels`, `configurations/trade/infrastructure/printforms/labels.go`). Товары и вид цен читаются через `readaccess`, цена — действующая на момент печати. Товар без цены на ценник не попадает, и сообщение его называет. Если вид цен хранит цены без НДС, это напечатано рядом с ценой. Пользователю нужны права `processing:print_labels:run`, чтение номенклатуры и, для цен, чтение видов цен и регистра «Цены номенклатуры» (`register:item_prices:read`). Они есть у ролей «Менеджер» и «Кладовщик». Политика полей, скрывающая цену в этом регистре, закрывает её и здесь. Вторая команда обработки, «Заполнить из поступлений», [считает этикетки по принятому товару](../trade/README.md#этикетки-на-принятый-товар). [Свой шаблон тенанта](#7-свой-шаблон-тенанта) на этикетки не действует.

## 6. Frontend

`AutoForm` показывает `PrintMenuButton` в слоте `printMenu` у `FormToolbar`, только если `capabilities.printForms === true` и документ сохранён. Кнопка загружает формы через `GET /api/v1/document/{routePrefix}/print-forms` (`usePrintForms`, кэш на сессию) и предлагает 🖨 HTML, 📄 PDF, 📃 DOCX. Тип `PrintFormSummary` — алиас сгенерированного контракта.

## 7. Свой шаблон тенанта

Администратор системы (роль, не выданное право `system:admin`) открывает «Администрирование → Шаблоны печатных форм» (`/admin/print-templates`). Свой шаблон заменяет страницу одной формы в HTML и PDF для всех пользователей тенанта; DOCX строится из той же `PrintData.Table` и остаётся стандартным. Шаблоны лежат в `sys_print_templates` базы тенанта (миграция `00012`), без строки форма печатается встроенным шаблоном.

**API** (`/api/v1/system/print-templates`, `RequireSystemAdmin`):

| Маршрут | Что делает |
|---|---|
| `GET /` | Все зарегистрированные формы: документ, форма, есть ли свой шаблон, его версия и время изменения |
| `GET /:entityKey/:formName` | Форма и текст для правки: свой шаблон или встроенная страница, записанная шаблоном (`{{template "styles"}}` и `{{template "table_form" .}}`) |
| `PUT /:entityKey/:formName` | Сохраняет шаблон вместо версии `version` (0 — шаблона ещё нет). Другая версия — `409`. Подтверждение входа `system.print_templates.write` |
| `POST /:entityKey/:formName/reset` | Удаляет шаблон версии `version`, форма снова стандартная. То же подтверждение |
| `POST /:entityKey/:formName/preview` | Выполняет несохранённый шаблон на документе `documentId` с правами вызывающего или на образце |

Сохранение и сброс — одна транзакция с записью `system.print_template_changed` в журнале событий (`internal/application/printtemplates`).

**Что может шаблон.** Автор шаблона — администратор, а данные — того, кто печатает, поэтому шаблон ограничен тем, что нужно печатной форме (`internal/infrastructure/printing/custom.go`, `printed_html.go`):

- шаблон пишет содержимое `<body>`; `<!DOCTYPE>`, `<head>` с политикой и `<title>` добавляет платформа;
- видны `.FormLabel` и `.Table` — та же подготовленная таблица, что у встроенной формы и DOCX. Заголовок колонки — `.Label`, а `$.Table.NumberColumn $i` говорит, число ли `$i`-е значение строки: `{{range $i, $v := .Values}}<td{{if $.Table.NumberColumn $i}} class="number"{{end}}>{{$v}}</td>{{end}}`;
- функции: `eq ne lt le gt ge and or not len index add`; нет `printf`, `call` и своих `{{define}}`/`{{block}}`, поэтому нет рекурсии;
- `{{range}}` перебирает только поле текущего значения (`.Rows`, `.Values`), не больше 32 циклов; внутри `{{range}}` `{{with}}` берёт только поле текущего значения, шаблоны платформы не подключаются. Так вложенные циклы проходят данные один раз, и работа шаблона ограничена объёмом документа;
- шаблон — до 64 КиБ, страница — до 4 МиБ; предел проверяется во время вывода;
- вывод проверяется по белому списку тегов и атрибутов печатного документа: нет ссылок, скриптов, фреймов, форм, `<meta>`, `<base>`, `<link>`, SVG; изображение — только `data:image/…;base64`; в стилях нет `@import`, экранирования и `url()` кроме `data:`.

Нарушение называется ошибкой валидации при сохранении (шаблон проверяется на образце) и при печати. Скомпилированный шаблон кешируется по хешу текста.

## 8. Файловая карта

```path
internal/domain/printing/registry.go — реестр форм
internal/domain/printing/data.go, table.go — PrintData и PrintTable
internal/infrastructure/printing/renderer.go — HTML-рендерер, FormatRawUnits
internal/infrastructure/printing/custom.go, printed_html.go — свой шаблон тенанта: правила, пределы, политика страницы
internal/domain/printing/override.go — шаблон тенанта и порт хранилища
internal/application/printtemplates/ — список, сохранение, сброс и предпросмотр шаблонов
internal/infrastructure/storage/postgres/print_template_repo.go — sys_print_templates
internal/infrastructure/http/v1/auto_print.go — AutoDocument.Print
configurations/trade/infrastructure/printforms/ — формы «Торговли»
internal/infrastructure/printing/templates/ — base.gohtml (styles, table_form), table.gohtml (страница с таблицей)
internal/infrastructure/printing/docx_renderer.go — DOCX
internal/domain/printing/picture.go, internal/infrastructure/printing/picture.go — рисунки и фотографии
internal/domain/printing/labels.go, internal/infrastructure/printing/labels.go — этикетки
internal/infrastructure/http/v1/handlers/print.go — DocumentPrintHandler
configurations/crypto/infrastructure/http/cryptohttp/cryptohandlers/crypto_invoice_print.go — данные формы инвойса
frontend/components/shared/print-menu-button.tsx, frontend/hooks/usePrintForms.ts — UI
frontend/lib/print-page.ts — печать готовой страницы из фрейма без скриптов
frontend/app/(main)/admin/print-templates/page.tsx, frontend/hooks/usePrintTemplates.ts — шаблоны тенанта
```

## Связанные документы
- [auth-security.md](auth-security.md) — RBAC, RLS и FLS, которые применяет печать.
- [../../deployments/pdf-renderer/README.md](../../deployments/pdf-renderer/README.md) — сервис PDF.
