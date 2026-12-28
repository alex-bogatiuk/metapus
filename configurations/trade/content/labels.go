package content

import (
	"context"
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/label_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// registerLabels declares the printing of price tags and labels. It only
// reads: one command shows the page to print, the other fills the form.
func registerLabels(reg *registry.Registry) {
	metadata.RegisterEnum[printforms.LabelTemplate]([]metadata.EnumValue{
		{Value: string(printforms.PriceTag), Label: "Ценник, лист A4"},
		{Value: string(printforms.ItemLabel), Label: "Этикетка 58 × 40 мм"},
	})
	reg.RegisterProcessing(registry.Processing[printforms.LabelParams]{
		Key: "print_labels", Label: "Печать ценников и этикеток", Subsystem: "Закупки и склад",
		Description: "Подберите товары или заполните их из поступления, проверьте макет и отправьте его на печать.",
		Commands: []processing.Command[printforms.LabelParams]{
			{Key: "layout", Label: "Показать макет", Validate: printforms.CheckLabels, Preview: printforms.Labels},
			{Key: "fill", Label: "Заполнить из поступлений", Preview: fillLabels},
		},
	})
}

// labelFill are the lines the form takes in place of its own.
type labelFill struct {
	Items    []labelFillItem    `json:"items"`
	Receipts []labelFillReceipt `json:"receipts"`
}

type labelFillItem struct {
	ItemID   id.ID     `json:"itemId"`
	Item     labelName `json:"item"`
	Quantity int       `json:"quantity"`
}

type labelFillReceipt struct {
	ReceiptID id.ID     `json:"receiptId"`
	Receipt   labelName `json:"receipt"`
}

type labelName struct {
	ID   id.ID  `json:"id"`
	Name string `json:"name"`
}

// fillLabels gives every item of the chosen receipts as many labels as were
// accepted, in its unit: what the supplier still owes gets none. Several
// receipts of one order add up; a part of a unit takes a whole label. Only
// posted receipts count, as nothing is accepted by the others.
func fillLabels(ctx context.Context, p printforms.LabelParams) (processing.Result, error) {
	if len(p.Receipts) == 0 {
		return processing.Result{}, apperror.NewValidation("Выберите приходную накладную").WithDetail("field", "receipts")
	}
	var chosen []id.ID
	for _, line := range p.Receipts {
		if !slices.Contains(chosen, line.ReceiptID) {
			chosen = append(chosen, line.ReceiptID)
		}
	}
	readable, err := readableWith(ctx, goods_receipt.Definition.Key, chosen, "goods.item_id", "goods.quantity")
	if err != nil {
		return processing.Result{}, err
	}
	if len(readable) < len(chosen) {
		return processing.Result{}, apperror.NewValidation("Приходная накладная удалена или к ней нет доступа. Уберите её из списка").WithDetail("field", "receipts")
	}
	receipts, err := label_repo.Receipts(ctx, chosen)
	if err != nil {
		return processing.Result{}, err
	}
	fill := labelFill{Items: []labelFillItem{}}
	for _, receipt := range receipts {
		if !receipt.Posted {
			return processing.Result{}, apperror.NewValidation(fmt.Sprintf("Приходная накладная %s не проведена, товар по ней ещё не принят", receipt.Number)).WithDetail("field", "receipts")
		}
		fill.Receipts = append(fill.Receipts, labelFillReceipt{ReceiptID: receipt.ID, Receipt: labelName{ID: receipt.ID, Name: receipt.Number}})
	}
	accepted, err := label_repo.Accepted(ctx, chosen)
	if err != nil {
		return processing.Result{}, err
	}
	items := make([]id.ID, len(accepted))
	for i, line := range accepted {
		items[i] = line.ItemID
	}
	names, err := printforms.ItemNames(ctx, items)
	if err != nil {
		return processing.Result{}, err
	}
	total := 0
	for _, line := range accepted {
		name, ok := names[line.ItemID]
		if !ok {
			continue
		}
		fill.Items = append(fill.Items, labelFillItem{ItemID: line.ItemID, Item: labelName{ID: line.ItemID, Name: name}, Quantity: line.Labels})
		total += line.Labels
	}
	message := fmt.Sprintf("Товаров: %d, этикеток: %d.", len(fill.Items), total)
	if skipped := len(accepted) - len(fill.Items); skipped > 0 {
		message += fmt.Sprintf(" Пропущено удалённых и недоступных товаров: %d.", skipped)
	}
	return processing.Output(message, fill)
}
