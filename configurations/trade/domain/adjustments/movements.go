package adjustments

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Move writes the document into the registers. Goods a customer gives back
// come into the free stock, goods for the supplier leave it: what is reserved
// for an order is not given back. The turnovers of sales and purchases name
// the invoice, by which the month closing finds the cost. What the invoice took
// from an order stays taken.
func Move(doc Document, out *accumulation.Movements) error {
	op := doc.Operation()
	if err := settlement_parties.ValidateOrganizationReference(op.Header.OrganizationID); err != nil {
		return err
	}
	if op.Invoice.IsZero() {
		return apperror.NewValidation("Выберите накладную")
	}
	m := mover{op: op, organization: *op.Header.OrganizationID, warehouse: id.Nil(), out: out}
	if *op.Warehouse != nil {
		m.warehouse = **op.Warehouse
	}
	if op.correction() {
		for _, line := range *op.Corrections {
			old, now := line.old(), line.now()
			if old.same(now) {
				continue
			}
			charID := analytics.RefOf(line.CharacteristicID)
			seriesID := analytics.RefOf(line.SeriesID)
			stocked := pricing.Stocked(line.ItemKind)
			less := old.Quantity - now.Quantity
			if stocked && less.IsPositive() {
				m.goods(line.ItemID, charID, seriesID, line.BinID, less)
			}
			if op.Side == settlements.Customers {
				m.sold(line.ItemID, charID, stocked, old.less(now))
				continue
			}
			// The closing takes the goods off at the cost they came at, and only
			// then restates the cost of the rest: two rows.
			gone, err := old.share(less, op.Header.VATMode)
			if err != nil {
				return apperror.NewValidation("Сумма строки превышает допустимое значение")
			}
			m.bought(line.ItemID, charID, gone)
			m.bought(line.ItemID, charID, old.less(gone).less(now))
		}
	} else {
		for _, line := range *op.Returns {
			charID := analytics.RefOf(line.CharacteristicID)
			seriesID := analytics.RefOf(line.SeriesID)
			m.goods(line.ItemID, charID, seriesID, line.BinID, line.Quantity)
			part := State{Quantity: line.Quantity, Amount: line.Amount, VATAmount: line.VATAmount, Total: line.Total}
			if op.Side == settlements.Customers {
				m.sold(line.ItemID, charID, true, part)
			} else {
				m.bought(line.ItemID, charID, part)
			}
		}
	}
	m.settle()
	return nil
}

type mover struct {
	op                      Operation
	organization, warehouse id.ID
	out                     *accumulation.Movements
}

// goods moves the quantity in the stock.
func (m mover) goods(itemID, charID, seriesID id.ID, bin *id.ID, quantity types.Quantity) {
	free := stock.Movement{
		OrganizationID: m.organization, WarehouseID: m.warehouse,
		ItemID: itemID, CharacteristicID: charID, SeriesID: seriesID,
		CustomerOrderID: stock.Free(), Quantity: quantity,
	}
	place := bin_stock.Movement{
		OrganizationID: m.organization, WarehouseID: m.warehouse,
		ItemID: itemID, CharacteristicID: charID, SeriesID: seriesID,
		BinID: bin_stock.BinOf(bin), Quantity: quantity,
	}
	kind := stock_operations.SalesReturn
	if m.op.correction() {
		kind = stock_operations.SalesCorrection
	}
	if m.op.Side == settlements.Customers {
		stock.Register.Receipt(m.out, free)
		bin_stock.Register.Receipt(m.out, place)
	} else {
		if kind = stock_operations.PurchaseReturn; m.op.correction() {
			kind = stock_operations.PurchaseCorrection
		}
		stock.Register.Expense(m.out, free)
		bin_stock.Register.Expense(m.out, place)
	}
	stock_operations.Register.Turnover(m.out, stock_operations.Movement{
		OrganizationID: m.organization, Kind: kind, WarehouseID: m.warehouse,
		ItemID: itemID, CharacteristicID: charID, CurrencyID: m.op.Header.CostCurrencyID, Quantity: quantity,
	})
}

// sold takes off from the sales.
func (m mover) sold(itemID, charID id.ID, stocked bool, off State) {
	if off.Quantity.IsZero() && off.VATAmount.IsZero() && off.Total.IsZero() {
		return // only the price reads otherwise
	}
	warehouse := m.warehouse
	if !stocked {
		warehouse = id.Nil()
	}
	sales.Register.Turnover(m.out, sales.Movement{
		OrganizationID: m.organization, WarehouseID: warehouse,
		ItemID: itemID, CharacteristicID: charID, CustomerID: *m.op.Party, CurrencyID: m.op.Header.CurrencyID, SourceDocument: m.op.Invoice,
		Quantity: -off.Quantity, Revenue: off.VATAmount - off.Total, VATAmount: -off.VATAmount,
	})
}

// bought takes off from the purchases, as the receipt put it there: VAT that is
// not deducted is part of the cost.
func (m mover) bought(itemID, charID id.ID, off State) {
	cost, deducted := off.Total-off.VATAmount, off.VATAmount
	if *m.op.Input != vat.Deduct {
		cost, deducted = off.Total, 0
	}
	if off.Quantity.IsZero() && cost.IsZero() && deducted.IsZero() {
		return
	}
	purchases.Register.Turnover(m.out, purchases.Movement{
		OrganizationID: m.organization, WarehouseID: m.warehouse,
		ItemID: itemID, CharacteristicID: charID, SupplierID: *m.op.Party, CurrencyID: m.op.Header.CurrencyID, SourceDocument: m.op.Invoice,
		Quantity: -off.Quantity, Amount: -cost, VATAmount: -deducted,
	})
}

// settle lowers the debt of the invoice and makes the rest an advance to pay
// back; what a correction adds is owed for the invoice.
func (m mover) settle() {
	h := m.op.Header
	if owed := -m.op.reduction(); owed.IsPositive() {
		m.owe(increase, settlements.Debt, m.op.Invoice, owed)
		return
	}
	if h.DebtAmount.IsPositive() {
		m.owe(decrease, settlements.Debt, m.op.Invoice, h.DebtAmount)
	}
	if h.RefundAmount.IsPositive() {
		m.owe(decrease, settlements.Advance, entity.TypedRef{}, h.RefundAmount)
	}
}

type direction bool

const (
	increase direction = true
	decrease direction = false
)

func (m mover) owe(in direction, kind settlements.Kind, document entity.TypedRef, amount types.MinorUnits) {
	h, party := m.op.Header, *m.op.Party
	contract := customer_settlements.ContractOf(h.ContractID)
	if m.op.Side == settlements.Suppliers {
		row := supplier_settlements.Movement{OrganizationID: m.organization, CounterpartyID: party, ContractID: contract, CurrencyID: h.CurrencyID, Kind: kind, SettlementDocument: document, Amount: amount}
		if in {
			supplier_settlements.Register.Receipt(m.out, row)
		} else {
			supplier_settlements.Register.Expense(m.out, row)
		}
		return
	}
	if payer := *m.op.Payer; payer != nil && !id.IsNil(*payer) {
		party = *payer
	}
	row := customer_settlements.Movement{OrganizationID: m.organization, CounterpartyID: party, ContractID: contract, CurrencyID: h.CurrencyID, Kind: kind, SettlementDocument: document, Amount: amount}
	if in {
		customer_settlements.Register.Receipt(m.out, row)
	} else {
		customer_settlements.Register.Expense(m.out, row)
	}
}
