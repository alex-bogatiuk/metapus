package printforms

import (
	"context"
	"strconv"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_shift"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/retail_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// RetailReceiptForm is the printed form for a KKM receipt.
var RetailReceiptForm = printing.PrintFormDef{
	Name: "standard", Label: "Кассовый чек", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard,
}

// RetailShiftForm is the Z-report / shift closing printed form.
var RetailShiftForm = printing.PrintFormDef{
	Name: "standard", Label: "Отчёт о закрытии смены", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard,
}

func receiptOperationLabel(op retail.ReceiptOperation) string {
	switch op {
	case retail.OperationSale:
		return "Розничная продажа"
	case retail.OperationReturn:
		return "Возврат продажи"
	case retail.OperationWorkOrderPayment:
		return "Оплата заказ-наряда"
	case retail.OperationWorkOrderRefund:
		return "Возврат оплаты заказ-наряда"
	default:
		return string(op)
	}
}

func paymentMethodLabel(m retail.PaymentMethod) string {
	switch m {
	case retail.PaymentCash:
		return "Наличные"
	case retail.PaymentCard:
		return "Банковская карта"
	case retail.PaymentSBP:
		return "СБП"
	default:
		return string(m)
	}
}

// RetailReceipt fills the printed KKM receipt form.
func RetailReceipt(ctx context.Context, doc *retail_receipt.RetailReceipt, policy *security.FieldPolicy) (*printing.PrintData, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("Печать недоступна: не удалось проверить права на чтение справочников")
	}
	visible := func(column string) bool { return policy == nil || policy.IsFieldAllowed(column) }
	lineVisible := func(column string) bool { return policy == nil || policy.IsTablePartFieldAllowed("goods", column) }

	location, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	units, err := postgres.CurrencyUnits(ctx, []id.ID{doc.CurrencyID})
	if err != nil {
		return nil, err
	}
	unit, scaled := units[doc.CurrencyID]
	scaled = scaled && visible("currency_id")
	money := func(allowed bool, v types.MinorUnits) string {
		switch {
		case !allowed:
			return hidden
		case !scaled:
			return strconv.FormatInt(v.MinorUnitsValue(), 10) + " мин. ед."
		default:
			return render.FormatMoney(v, unit.DecimalPlaces)
		}
	}
	sum := func(allowed bool, v types.MinorUnits) string {
		value := money(allowed, v)
		if allowed && scaled {
			value += " " + unit.Code
		}
		return value
	}

	readOne := func(entityKey string, ref *id.ID) string {
		if ref == nil || id.IsNil(*ref) {
			return notSet
		}
		rows, err := reads.ReadIDs(ctx, entityKey, []id.ID{*ref})
		if err != nil || len(rows) == 0 {
			return hidden
		}
		for _, k := range []string{"name", "number"} {
			if s, ok := rows[0].Fields[k].(string); ok && s != "" {
				return s
			}
		}
		return notSet
	}

	subtitle := "№ " + text(visible("number"), doc.Number)
	if visible("date") && !doc.Date.IsZero() {
		subtitle += " от " + doc.Date.In(location).Format("02.01.2006 15:04")
	}
	headerRows := [][]printing.PrintHeaderField{
		{{Label: "Организация", Value: refField(visible("organization_id"), readOne("organization", doc.OrganizationID))}, {Label: "Операция", Value: refField(visible("operation"), receiptOperationLabel(doc.Operation))}},
		{{Label: "Касса ККМ", Value: refField(visible("pos_register_id"), readOne("pos_register", &doc.PosRegisterID))}, {Label: "Покупатель", Value: refField(visible("customer_id"), readOne("counterparty", &doc.CustomerID))}},
	}
	if visible("pos_register_id") && visible("total_amount") && visible("operation") {
		entries, err := (retail_repo.Reader{}).Entries(ctx, id.Nil(), doc.ID)
		if err != nil {
			return nil, err
		}
		if len(entries) > 0 && entries[0].Document != nil {
			proof := entries[0].Document
			headerRows = append(headerRows, []printing.PrintHeaderField{{Label: "ФН", Value: proof.Drive}, {Label: "ФД", Value: proof.Number}, {Label: "ФП", Value: proof.Sign}})
		}
	}
	subtitle += " · Учётная копия, не фискальный документ"
	if doc.WorkOrderID != nil {
		headerRows = append(headerRows, []printing.PrintHeaderField{{Label: "Заказ-наряд", Value: refField(visible("work_order_id"), readOne("work_order", doc.WorkOrderID))}})
	}

	showChar := false
	showSeries := false
	if lineVisible("characteristic_id") {
		for _, g := range doc.Goods {
			if g.CharacteristicID != nil && !id.IsNil(*g.CharacteristicID) {
				showChar = true
				break
			}
		}
	}
	if lineVisible("series_id") {
		for _, g := range doc.Goods {
			if g.SeriesID != nil && !id.IsNil(*g.SeriesID) {
				showSeries = true
				break
			}
		}
	}
	columns := []printing.PrintColumn{{Label: "№"}, {Label: "Наименование"}}
	if showChar {
		columns = append(columns, printing.PrintColumn{Label: "Характеристика"})
	}
	if showSeries {
		columns = append(columns, printing.PrintColumn{Label: "Серия (партия)"})
	}
	columns = append(columns, printing.PrintColumn{Label: "Количество", Number: true}, printing.PrintColumn{Label: "Цена", Number: true}, printing.PrintColumn{Label: "Всего", Number: true})
	var rows []printing.PrintTableRow
	if len(doc.Goods) > 0 {
		itemIDs := make([]id.ID, len(doc.Goods))
		var charIDs, seriesIDs []id.ID
		for i, g := range doc.Goods {
			itemIDs[i] = g.ItemID
			if showChar && g.CharacteristicID != nil {
				charIDs = append(charIDs, *g.CharacteristicID)
			}
			if showSeries && g.SeriesID != nil {
				seriesIDs = append(seriesIDs, *g.SeriesID)
			}
		}
		itemNames := map[id.ID]string{}
		if lineVisible("item_id") {
			if fetched, err := reads.ReadIDs(ctx, "item", itemIDs); err == nil {
				for _, r := range fetched {
					if name, ok := r.Fields["name"].(string); ok {
						itemNames[r.ID] = name
					}
				}
			}
		}
		charNames := map[id.ID]string{}
		if showChar && len(charIDs) > 0 {
			if fetched, err := reads.ReadIDs(ctx, "item_characteristic", unique(charIDs)); err == nil {
				for _, r := range fetched {
					if name, ok := r.Fields["name"].(string); ok {
						charNames[r.ID] = name
					}
				}
			}
		}
		seriesNames := map[id.ID]string{}
		if showSeries && len(seriesIDs) > 0 {
			if fetched, err := reads.ReadIDs(ctx, "item_series", unique(seriesIDs)); err == nil {
				for _, r := range fetched {
					if name, ok := r.Fields["name"].(string); ok {
						seriesNames[r.ID] = name
					}
				}
			}
		}
		for i, g := range doc.Goods {
			name := hidden
			if lineVisible("item_id") {
				if n, ok := itemNames[g.ItemID]; ok {
					name = n
				}
			}
			qty := hidden
			if lineVisible("quantity") {
				qty = formatQuantity(g.Quantity)
			}
			values := []string{strconv.Itoa(i + 1), name}
			if showChar {
				values = append(values, refName(charNames, g.CharacteristicID))
			}
			if showSeries {
				values = append(values, refName(seriesNames, g.SeriesID))
			}
			values = append(values, qty, money(lineVisible("price"), g.Price), money(lineVisible("total"), g.Total))
			rows = append(rows, printing.PrintTableRow{Values: values})
		}
	} else if doc.WorkOrderID != nil {
		values := []string{"1", receiptOperationLabel(doc.Operation) + " № " + readOne("work_order", doc.WorkOrderID)}
		if showChar {
			values = append(values, notSet)
		}
		if showSeries {
			values = append(values, notSet)
		}
		values = append(values, "1", money(visible("total_amount"), doc.TotalAmount), money(visible("total_amount"), doc.TotalAmount))
		rows = append(rows, printing.PrintTableRow{Values: values})
	}

	totals := []printing.PrintTotalLine{{Label: "Итого", Value: sum(visible("total_amount"), doc.TotalAmount), Grand: true}}
	for _, p := range doc.Payments {
		totals = append(totals, printing.PrintTotalLine{
			Label: paymentMethodLabel(p.Method),
			Value: sum(visible("total_amount"), p.Amount),
		})
	}
	return &printing.PrintData{
		FormLabel: RetailReceiptForm.Label,
		Table: &printing.PrintTable{
			Title:          RetailReceiptForm.Label,
			Subtitle:       subtitle,
			HeaderRows:     headerRows,
			Columns:        columns,
			Rows:           rows,
			Totals:         totals,
			SignatureBlock: printing.HorizontalSignatures("Кассир"),
		},
	}, nil
}

// RetailShift fills the shift closing report (Z-отчёт / итоги смены по способам оплаты).
func RetailShift(ctx context.Context, doc *retail_shift.RetailShift, policy *security.FieldPolicy) (*printing.PrintData, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("Печать недоступна: не удалось проверить права на чтение справочников")
	}
	visible := func(column string) bool { return policy == nil || policy.IsFieldAllowed(column) }
	location, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	units, err := postgres.CurrencyUnits(ctx, []id.ID{doc.CurrencyID})
	if err != nil {
		return nil, err
	}
	unit, scaled := units[doc.CurrencyID]
	scaled = scaled && visible("currency_id")
	money := func(allowed bool, v types.MinorUnits) string {
		switch {
		case !allowed:
			return hidden
		case !scaled:
			return strconv.FormatInt(v.MinorUnitsValue(), 10) + " мин. ед."
		default:
			return render.FormatMoney(v, unit.DecimalPlaces)
		}
	}
	sum := func(allowed bool, v types.MinorUnits) string {
		value := money(allowed, v)
		if allowed && scaled {
			value += " " + unit.Code
		}
		return value
	}
	readOne := func(entityKey string, ref *id.ID) string {
		if ref == nil || id.IsNil(*ref) {
			return notSet
		}
		rows, err := reads.ReadIDs(ctx, entityKey, []id.ID{*ref})
		if err != nil || len(rows) == 0 {
			return hidden
		}
		if s, ok := rows[0].Fields["name"].(string); ok && s != "" {
			return s
		}
		return notSet
	}

	subtitle := "№ " + text(visible("number"), doc.Number)
	if visible("opened_at") && !doc.OpenedAt.IsZero() {
		subtitle += " · открыта " + doc.OpenedAt.In(location).Format("02.01.2006 15:04")
	}
	if visible("closed_at") && doc.ClosedAt != nil {
		subtitle += " · закрыта " + doc.ClosedAt.In(location).Format("02.01.2006 15:04")
	}
	statusLabel := "Открыта"
	if doc.Status == retail.ShiftClosed {
		statusLabel = "Закрыта"
	}
	headerRows := [][]printing.PrintHeaderField{
		{{Label: "Организация", Value: refField(visible("organization_id"), readOne("organization", doc.OrganizationID))}, {Label: "Касса ККМ", Value: refField(visible("pos_register_id"), readOne("pos_register", &doc.PosRegisterID))}},
		{{Label: "Кассир", Value: refField(visible("cashier_id"), readOne("employee", doc.CashierID))}, {Label: "Состояние", Value: refField(visible("status"), statusLabel)}},
	}

	columns := []printing.PrintColumn{
		{Label: "Показатель"}, {Label: "Наличные", Number: true}, {Label: "Карта", Number: true}, {Label: "СБП", Number: true}, {Label: "Итого", Number: true},
	}
	rows := []printing.PrintTableRow{
		{Values: []string{"Розничные продажи", money(visible("sales_cash"), doc.SalesCash), money(visible("sales_card"), doc.SalesCard), money(visible("sales_sbp"), doc.SalesSBP), money(visible("sales_cash"), doc.SalesCash+doc.SalesCard+doc.SalesSBP)}},
		{Values: []string{"Возвраты продаж", money(visible("returns_cash"), doc.ReturnsCash), money(visible("returns_card"), doc.ReturnsCard), money(visible("returns_sbp"), doc.ReturnsSBP), money(visible("returns_cash"), doc.ReturnsCash+doc.ReturnsCard+doc.ReturnsSBP)}},
		{Values: []string{"Оплата заказ-нарядов", money(visible("work_order_cash"), doc.WorkOrderCash), money(visible("work_order_card"), doc.WorkOrderCard), money(visible("work_order_sbp"), doc.WorkOrderSBP), money(visible("work_order_cash"), doc.WorkOrderCash+doc.WorkOrderCard+doc.WorkOrderSBP)}},
		{Values: []string{"Возвраты по нарядам", money(visible("work_order_refund_cash"), doc.WorkOrderRefundCash), money(visible("work_order_refund_card"), doc.WorkOrderRefundCard), money(visible("work_order_refund_sbp"), doc.WorkOrderRefundSBP), money(visible("work_order_refund_cash"), doc.WorkOrderRefundCash+doc.WorkOrderRefundCard+doc.WorkOrderRefundSBP)}},
		{Values: []string{"Итого за смену", money(visible("total_cash"), doc.TotalCash), money(visible("total_card"), doc.TotalCard), money(visible("total_sbp"), doc.TotalSBP), money(visible("total_amount"), doc.TotalAmount)}},
	}

	totals := []printing.PrintTotalLine{
		{Label: "Наличные на начало смены", Value: sum(visible("opening_cash"), doc.OpeningCash)},
		{Label: "Внесения наличных", Value: sum(visible("cash_in"), doc.CashIn)},
		{Label: "Выемки наличных", Value: sum(visible("cash_out"), doc.CashOut)},
		{Label: "Наличные в кассе ККМ на конец смены", Value: sum(visible("closing_cash"), doc.ClosingCash), Grand: true},
	}
	return &printing.PrintData{
		FormLabel: RetailShiftForm.Label,
		Table: &printing.PrintTable{
			Title:          RetailShiftForm.Label,
			Subtitle:       subtitle,
			HeaderRows:     headerRows,
			Columns:        columns,
			Rows:           rows,
			Totals:         totals,
			SignatureBlock: printing.HorizontalSignatures("Кассир", "Старший кассир"),
		},
	}, nil
}

func refField(allowed bool, value string) string {
	if !allowed {
		return hidden
	}
	return value
}
