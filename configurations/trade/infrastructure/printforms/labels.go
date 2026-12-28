package printforms

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/item_prices"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/price_type_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
)

// LabelTemplate is what a label is for; it decides its size and content.
type LabelTemplate string

const (
	// PriceTag goes to the shelf: many on an A4 sheet, each with a price.
	PriceTag LabelTemplate = "price_tag"
	// ItemLabel goes on the goods: one per page of a label printer.
	ItemLabel LabelTemplate = "item_label"
)

// LabelParams are the parameters of the label printing.
type LabelParams struct {
	Template    LabelTemplate `json:"template" meta:"label:Шаблон,default:price_tag" binding:"required,oneof=price_tag item_label"`
	PriceTypeID *id.ID        `json:"priceTypeId" meta:"label:Вид цен,ref:price_type"`
	// Receipts are where the lines may be filled from; the layout ignores them.
	Receipts []LabelReceipt `json:"receipts" meta:"label:Поступления" binding:"max=100"`
	Items    []LabelLine    `json:"items" meta:"label:Товары" binding:"max=1000"`
}

// LabelReceipt is a posted goods receipt whose goods need labels.
type LabelReceipt struct {
	ReceiptID id.ID `json:"receiptId" meta:"label:Приходная накладная,ref:goods_receipt" binding:"required"`
}

// LabelLine is an item and the number of its labels.
type LabelLine struct {
	ItemID   id.ID `json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	Quantity int   `json:"quantity" meta:"label:Экземпляров,default:1" binding:"required,min=1,max=1000"`
}

// CheckLabels checks what the parameters must hold together.
func CheckLabels(_ context.Context, p LabelParams) error {
	if len(p.Items) == 0 {
		return apperror.NewValidation("Товары: добавьте хотя бы одну строку").WithDetail("field", "items")
	}
	if p.Template == PriceTag && p.PriceTypeID == nil {
		return apperror.NewValidation("Укажите вид цен: на ценнике должна быть цена").WithDetail("field", "priceTypeId")
	}
	return nil
}

// Labels lays out the labels of the chosen items as the reader may see them.
// A price tag without a price is left out and named in the message.
func Labels(ctx context.Context, p LabelParams) (processing.Result, error) {
	goods, err := labelItems(ctx, p.Items)
	if err != nil {
		return processing.Result{}, err
	}
	now := time.Now()
	prices, err := labelPrices(ctx, p, now)
	if err != nil {
		return processing.Result{}, err
	}
	location, err := postgres.TenantLocation(ctx)
	if err != nil {
		return processing.Result{}, err
	}

	labels := printing.Labels{Title: "Этикетки", Format: printing.LabelRoll}
	if p.Template == PriceTag {
		labels.Title, labels.Format = "Ценники", printing.LabelSheet
	}
	var unpriced []string
	total := 0
	for i, line := range p.Items {
		good := goods[line.ItemID]
		if good.name == "" {
			return processing.Result{}, apperror.NewValidation(fmt.Sprintf("Строка %d: выберите товар. Это группа, удалённая позиция или к ней нет доступа", i+1)).
				WithDetail("row", i+1)
		}
		price, priced := prices.values[line.ItemID]
		if p.PriceTypeID != nil && !priced && !slices.Contains(unpriced, good.name) {
			unpriced = append(unpriced, good.name)
		}
		label := printing.Label{Title: good.name, Lines: good.lines, Price: price, Copies: line.Quantity}
		if priced {
			label.Footer = prices.note
			if good.unit != "" {
				label.Footer = "за " + good.unit + label.Footer
			}
		}
		if p.Template == PriceTag {
			if !priced {
				continue
			}
			label.Footer = strings.TrimPrefix(label.Footer+" · "+now.In(location).Format("02.01.2006"), " · ")
		}
		labels.Items = append(labels.Items, label)
		total += line.Quantity
	}
	if len(labels.Items) == 0 {
		return processing.Result{}, apperror.NewValidation("У выбранных товаров нет цены этого вида. " + listed(unpriced))
	}
	page, err := render.Labels(labels)
	if err != nil {
		return processing.Result{}, err
	}
	message := fmt.Sprintf("%s: %d.", labels.Title, total)
	if len(unpriced) > 0 {
		missing := " Без цены: "
		if p.Template == PriceTag {
			missing = " Нет цены, ценники не напечатаются: "
		}
		message += missing + listed(unpriced)
	}
	return processing.Result{Message: message, Page: page}, nil
}

// ItemNames reads the names of the items a label can be printed for (labelItems).
func ItemNames(ctx context.Context, items []id.ID) (map[id.ID]string, error) {
	lines := make([]LabelLine, len(items))
	for i, key := range items {
		lines[i].ItemID = key
	}
	goods, err := labelItems(ctx, lines)
	if err != nil {
		return nil, err
	}
	names := make(map[id.ID]string, len(goods))
	for key, good := range goods {
		if good.name != "" {
			names[key] = good.name
		}
	}
	return names, nil
}

type labelItem struct {
	name, unit string
	lines      []string
}

// labelItems reads the items as the reader may; an item they may not read, a
// marked one and a group are missing.
func labelItems(ctx context.Context, lines []LabelLine) (map[id.ID]labelItem, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("Печать недоступна: не удалось проверить права на чтение справочников")
	}
	ids := make([]id.ID, len(lines))
	for i, line := range lines {
		ids[i] = line.ItemID
	}
	rows, err := reads.ReadIDs(ctx, item.Definition.Key, ids)
	if err != nil {
		return nil, err
	}
	goods := make(map[id.ID]labelItem, len(rows))
	for _, row := range rows {
		value := func(field string) string {
			s, _ := row.Fields[field].(string)
			return strings.TrimSpace(s)
		}
		if folder, _ := row.Fields["isFolder"].(bool); folder {
			continue
		}
		good := labelItem{name: value("name"), unit: value("unit")}
		if article := value("article"); article != "" {
			good.lines = append(good.lines, "Арт. "+article)
		}
		if manufacturer := value("manufacturer"); manufacturer != "" {
			good.lines = append(good.lines, manufacturer)
		}
		if code := value("code"); code != "" {
			good.lines = append(good.lines, "Код "+code)
		}
		goods[row.ID] = good
	}
	return goods, nil
}

type priceList struct {
	values map[id.ID]string
	note   string // what the price leaves out
}

// labelPrices reads the prices of the chosen type valid now, those the user
// may read in the item prices register.
func labelPrices(ctx context.Context, p LabelParams, now time.Time) (priceList, error) {
	if p.PriceTypeID == nil {
		return priceList{}, nil
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return priceList{}, apperror.NewForbidden("Печать недоступна: не удалось проверить права на чтение справочников")
	}
	found, err := reads.ReadIDs(ctx, price_type.Definition.Key, []id.ID{*p.PriceTypeID})
	if err != nil {
		return priceList{}, err
	}
	if len(found) == 0 {
		return priceList{}, apperror.NewValidation("Вид цен не найден. Выберите другой").WithDetail("field", "priceTypeId")
	}
	list := priceList{values: map[id.ID]string{}}
	if without, _ := found[0].Fields["withoutVat"].(bool); without {
		list.note = " без НДС"
	}
	items := make([]id.ID, len(p.Items))
	for i, line := range p.Items {
		items[i] = line.ItemID
	}
	rule, err := price_type.RuleFor(ctx, price_type_repo.Reader{ReadOnly: true}, *p.PriceTypeID)
	if err != nil {
		return priceList{}, err
	}
	records, err := item_prices.Register.SliceLast(ctx, now, information.Filter{"price_type_id": rule.Root, "item_id": unique(items)})
	if err != nil {
		return priceList{}, apperror.NewInternal(fmt.Errorf("print labels: read item prices: %w", err))
	}
	records, err = readaccess.ReadableRecords(ctx, reads, item_prices.Register.Key(), records, "price_type_id", "item_id", "price", "currency_id")
	if apperror.IsForbidden(err) {
		return priceList{}, apperror.NewForbidden("Нет доступа к ценам номенклатуры")
	}
	if err != nil {
		return priceList{}, err
	}
	currencies := make([]id.ID, len(records))
	for i, record := range records {
		currencies[i] = record.CurrencyID
	}
	units, err := postgres.CurrencyUnits(ctx, unique(currencies))
	if err != nil {
		return priceList{}, err
	}
	for _, record := range records {
		if unit, ok := units[record.CurrencyID]; ok && record.Price.IsPositive() {
			price, err := rule.Apply(record.Price)
			if err != nil {
				return priceList{}, err
			}
			list.values[record.ItemID] = render.FormatMoney(price, unit.DecimalPlaces) + " " + unit.Code
		}
	}
	return list, nil
}

// listed names the first few items and counts the rest.
func listed(names []string) string {
	const shown = 5
	if len(names) <= shown {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s и ещё %d", strings.Join(names[:shown], ", "), len(names)-shown)
}
