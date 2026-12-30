package work_order

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/proportion"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Consume gives a work order kept with the workshop what the workshop has for
// it, all of which closing consumes. It is called before each posting.
func (e *WorkOrder) Consume(has []work_in_progress.Movement) { e.consumed = has }

// part is a quantity of a line that came from one warehouse.
type part struct {
	warehouse id.ID
	quantity  types.Quantity
}

// parts are the warehouses the goods of each stock line came from: the work
// order's own or, with the workshop, those that issued them.
func (e *WorkOrder) parts() ([][]part, error) {
	lines := e.StockLines()
	parts := make([][]part, len(lines))
	for n, l := range lines {
		if !e.WorkshopStock {
			parts[n] = []part{{e.Warehouse(), l.Quantity}}
			continue
		}
		var given types.Quantity
		for _, m := range e.consumed {
			if m.LineCode != work_in_progress.Line(*l.Code) {
				continue
			}
			given += m.Quantity
			if i := slices.IndexFunc(parts[n], func(p part) bool { return p.warehouse == m.WarehouseID }); i >= 0 {
				parts[n][i].quantity += m.Quantity
			} else {
				parts[n] = append(parts[n], part{m.WarehouseID, m.Quantity})
			}
		}
		if given != l.Quantity {
			return nil, apperror.NewInternal(fmt.Errorf("work order %s: the workshop has %s of line %d, which consumes %s", e.ID, given, *l.Code, l.Quantity))
		}
	}
	return parts, nil
}

// RegisterMovements replaces all earlier movements. Reopening the work order
// therefore releases its entire consumption and clears the sale. The document
// date drives both the register period and the inventory cost sequence.
func (e *WorkOrder) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if e.Status != state.Closed {
		return nil
	}
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	if len(e.Materials) > 0 && (e.CostCurrencyID == nil || id.IsNil(*e.CostCurrencyID)) {
		return apperror.NewValidation("Проверьте валюту учёта материалов")
	}
	parts, err := e.parts()
	if err != nil {
		return err
	}
	org, warehouse := *e.OrganizationID, e.Warehouse()
	if e.TotalAmount > 0 {
		m := customer_settlements.Movement{
			OrganizationID: org, CounterpartyID: e.EffectivePayerID(), ContractID: customer_settlements.ContractOf(e.ContractID), CurrencyID: e.CurrencyID,
			Kind: settlements.Debt, SettlementDocument: entity.NewTypedRef(settlements.WorkOrder, e.ID), Amount: e.TotalAmount,
		}
		customer_settlements.Register.Receipt(out, m)
		if e.AppliedAdvance > 0 {
			m.Amount = e.AppliedAdvance
			customer_settlements.Register.Expense(out, m)
			m.Kind = settlements.Advance
			customer_settlements.Register.Receipt(out, m)
		}
	}
	// The issues have taken the goods from the warehouse already: here they
	// leave the workshop, a material for its work.
	works := map[string]string{}
	for _, l := range e.Materials {
		works[work_in_progress.Line(l.Code)] = strconv.Itoa(l.WorkCode)
	}
	for _, m := range e.consumed {
		m.WorkCode = works[m.LineCode]
		work_in_progress.Register.Expense(out, m)
	}
	// Without the workshop the goods leave the warehouse here, so the order that supplied them is
	// done with them too: its reserve is spent and it awaits them no more.
	for _, l := range e.StockLines() {
		if e.WorkshopStock {
			break
		}
		if l.Supplied.IsPositive() {
			if e.SupplyOrderID == nil || *l.OrderLine == nil {
				return apperror.NewInternal(fmt.Errorf("work order %s: supplied goods name no order line", e.ID))
			}
			customer_orders.Register.Expense(out, customer_orders.Movement{
				OrganizationID: org, CustomerOrderID: *e.SupplyOrderID, OrderLine: customer_orders.Line(**l.OrderLine),
				ItemID: l.ItemID, CharacteristicID: analytics.RefOf(l.CharacteristicID), Quantity: *l.Supplied,
			})
		}
		if l.Reserve.IsPositive() {
			if e.SupplyOrderID == nil {
				return apperror.NewInternal(fmt.Errorf("work order %s: a reserve names no order", e.ID))
			}
			stock.Register.Expense(out, stock.Movement{
				OrganizationID: org, WarehouseID: warehouse, ItemID: l.ItemID,
				CharacteristicID: analytics.RefOf(l.CharacteristicID), SeriesID: analytics.RefOf(l.SeriesID),
				CustomerOrderID: *e.SupplyOrderID, Quantity: *l.Reserve,
			})
		}
		if free := l.Quantity - *l.Reserve; free.IsPositive() {
			stock.Register.Expense(out, stock.Movement{
				OrganizationID: org, WarehouseID: warehouse, ItemID: l.ItemID,
				CharacteristicID: analytics.RefOf(l.CharacteristicID), SeriesID: analytics.RefOf(l.SeriesID),
				CustomerOrderID: stock.Free(), Quantity: free,
			})
		}
		bin_stock.Register.Expense(out, bin_stock.Movement{
			OrganizationID: org, WarehouseID: warehouse, ItemID: l.ItemID,
			CharacteristicID: analytics.RefOf(l.CharacteristicID), SeriesID: analytics.RefOf(l.SeriesID),
			BinID: bin_stock.BinOf(l.BinID), Quantity: l.Quantity,
		})
	}
	for _, l := range e.Works {
		sales.Register.Turnover(out, sales.Movement{
			OrganizationID: org, WorkOrderID: e.ID, WorkCode: strconv.Itoa(l.WorkCode), ItemID: l.ItemID, CustomerID: e.CustomerID, CurrencyID: e.CurrencyID,
			Quantity: l.Quantity, Revenue: l.Total - l.VATAmount, VATAmount: l.VATAmount,
		})
	}
	for i, l := range e.Goods {
		quantity, revenue, tax := l.Quantity, l.Total-l.VATAmount, l.VATAmount
		for _, p := range parts[i] {
			m := sales.Movement{
				OrganizationID: org, WorkOrderID: e.ID, WarehouseID: p.warehouse, ItemID: l.ItemID,
				CharacteristicID: analytics.RefOf(l.CharacteristicID), CustomerID: e.CustomerID, CurrencyID: e.CurrencyID,
				Quantity: p.quantity,
			}
			// The last part takes what is left, so the parts add up to the line.
			if m.Revenue, err = proportion.Of(revenue, p.quantity, quantity); err != nil {
				return err
			}
			if m.VATAmount, err = proportion.Of(tax, p.quantity, quantity); err != nil {
				return err
			}
			quantity, revenue, tax = quantity-p.quantity, revenue-m.Revenue, tax-m.VATAmount
			sales.Register.Turnover(out, m)
		}
	}
	// A material has no revenue or VAT. Its warehouse expense is valued by
	// the month closing and attributed to the work identified by the same code.
	for i, l := range e.Materials {
		for _, p := range parts[len(e.Goods)+i] {
			stock_operations.Register.Turnover(out, stock_operations.Movement{
				OrganizationID: org, Kind: stock_operations.Consumption, WorkOrderID: e.ID, WorkCode: strconv.Itoa(l.WorkCode),
				WarehouseID: p.warehouse, ItemID: l.ItemID, CharacteristicID: analytics.RefOf(l.CharacteristicID), CurrencyID: *e.CostCurrencyID, Quantity: p.quantity,
			})
		}
	}
	return nil
}

var _ accumulation.Source = (*WorkOrder)(nil)
