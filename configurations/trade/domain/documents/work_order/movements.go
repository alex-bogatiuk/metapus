package work_order

import (
	"context"
	"fmt"
	"strconv"

	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
)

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
	// The goods leave the warehouse here, so the order that supplied them is
	// done with them too: its reserve is spent and it awaits them no more.
	for _, l := range e.StockLines() {
		if l.Supplied.IsPositive() {
			if e.SupplyOrderID == nil || *l.OrderLine == nil {
				return apperror.NewInternal(fmt.Errorf("work order %s: supplied goods name no order line", e.ID))
			}
			customer_orders.Register.Expense(out, customer_orders.Movement{
				OrganizationID: org, CustomerOrderID: *e.SupplyOrderID, OrderLine: customer_orders.Line(**l.OrderLine), ItemID: l.ItemID, Quantity: *l.Supplied,
			})
		}
		if l.Reserve.IsPositive() {
			if e.SupplyOrderID == nil {
				return apperror.NewInternal(fmt.Errorf("work order %s: a reserve names no order", e.ID))
			}
			stock.Register.Expense(out, stock.Movement{OrganizationID: org, WarehouseID: warehouse, ItemID: l.ItemID, CustomerOrderID: *e.SupplyOrderID, Quantity: *l.Reserve})
		}
		if free := l.Quantity - *l.Reserve; free.IsPositive() {
			stock.Register.Expense(out, stock.Movement{OrganizationID: org, WarehouseID: warehouse, ItemID: l.ItemID, CustomerOrderID: stock.Free(), Quantity: free})
		}
		bin_stock.Register.Expense(out, bin_stock.Movement{OrganizationID: org, WarehouseID: warehouse, ItemID: l.ItemID, BinID: bin_stock.BinOf(l.BinID), Quantity: l.Quantity})
	}
	for _, l := range e.Works {
		sales.Register.Turnover(out, sales.Movement{
			OrganizationID: org, WorkOrderID: e.ID, WorkCode: strconv.Itoa(l.WorkCode), ItemID: l.ItemID, CustomerID: e.CustomerID, CurrencyID: e.CurrencyID,
			Quantity: l.Quantity, Revenue: l.Total - l.VATAmount, VATAmount: l.VATAmount,
		})
	}
	for _, l := range e.Goods {
		sales.Register.Turnover(out, sales.Movement{
			OrganizationID: org, WorkOrderID: e.ID, WarehouseID: warehouse, ItemID: l.ItemID, CustomerID: e.CustomerID, CurrencyID: e.CurrencyID,
			Quantity: l.Quantity, Revenue: l.Total - l.VATAmount, VATAmount: l.VATAmount,
		})
	}
	// A material has no revenue or VAT. Its warehouse expense is valued by
	// the month closing and attributed to the work identified by the same code.
	for _, l := range e.Materials {
		stock_operations.Register.Turnover(out, stock_operations.Movement{
			OrganizationID: org, Kind: stock_operations.Consumption, WorkOrderID: e.ID, WorkCode: strconv.Itoa(l.WorkCode),
			WarehouseID: warehouse, ItemID: l.ItemID, CurrencyID: *e.CostCurrencyID, Quantity: l.Quantity,
		})
	}
	return nil
}

var _ accumulation.Source = (*WorkOrder)(nil)
