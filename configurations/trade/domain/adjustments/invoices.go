package adjustments

import (
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// IssueOf is a goods issue as its adjustments see it.
func IssueOf(e *goods_issue.GoodsIssue) Invoice {
	v := Invoice{
		Ref: entity.NewTypedRef(goods_issue.Definition.Name, e.ID), Date: e.Date, PartyID: e.CustomerID, PayerID: e.PayerID, ContractID: e.ContractID,
		Warehouse: e.WarehouseID, CurrencyID: e.CurrencyID, Mode: e.VATMode, Lines: make([]InvoiceLine, len(e.Goods)),
	}
	if e.OrganizationID != nil {
		v.OrganizationID = *e.OrganizationID
	}
	for i, l := range e.Goods {
		v.Lines[i] = InvoiceLine{
			Number: i + 1, ItemID: l.ItemID, CharacteristicID: clone(l.CharacteristicID), SeriesID: clone(l.SeriesID), Kind: l.ItemKind,
			State: State{Quantity: l.Quantity, Price: l.Price, Amount: l.Amount, RateID: l.VATRateID, VATAmount: l.VATAmount, Total: l.Total},
		}
	}
	return v
}

// ReceiptOf is a goods receipt as its adjustments see it.
func ReceiptOf(e *goods_receipt.GoodsReceipt) Invoice {
	v := Invoice{
		Ref: entity.NewTypedRef(goods_receipt.Definition.Name, e.ID), Date: e.Date, PartyID: e.SupplierID, ContractID: e.ContractID,
		Warehouse: new(e.WarehouseID), CurrencyID: e.CurrencyID, Mode: e.VATMode, Input: e.InputVAT, Lines: make([]InvoiceLine, len(e.Goods)),
	}
	if e.OrganizationID != nil {
		v.OrganizationID = *e.OrganizationID
	}
	for i, l := range e.Goods {
		v.Lines[i] = InvoiceLine{
			Number: i + 1, ItemID: l.ItemID, CharacteristicID: clone(l.CharacteristicID), SeriesID: clone(l.SeriesID), Kind: item.Goods,
			State: State{Quantity: l.Quantity, Price: l.Price, Amount: l.Amount, RateID: l.VATRateID, VATAmount: l.VATAmount, Total: l.Total},
		}
	}
	return v
}

// same reports whether the invoice is still what its adjustments are of.
func (v *Invoice) same(other Invoice) bool {
	ref := func(a, b *id.ID) bool {
		if a != nil && id.IsNil(*a) {
			a = nil
		}
		if b != nil && id.IsNil(*b) {
			b = nil
		}
		return sameRef(a, b)
	}
	return v.Date.Equal(other.Date) && v.OrganizationID == other.OrganizationID && v.PartyID == other.PartyID && ref(v.PayerID, other.PayerID) &&
		ref(v.ContractID, other.ContractID) && ref(v.Warehouse, other.Warehouse) && v.CurrencyID == other.CurrencyID && v.Mode == other.Mode && v.Input == other.Input &&
		slices.EqualFunc(v.Lines, other.Lines, func(a, b InvoiceLine) bool {
			return a.Number == b.Number && a.ItemID == b.ItemID && ref(a.CharacteristicID, b.CharacteristicID) &&
				ref(a.SeriesID, b.SeriesID) && a.Kind == b.Kind && a.same(b.State)
		})
}
