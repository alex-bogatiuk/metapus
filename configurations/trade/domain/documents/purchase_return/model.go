// Package purchase_return is the return to a supplier (Возврат поставщику): goods of a
// goods receipt that went back.
package purchase_return

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/adjustments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "purchase_return", Name: "PurchaseReturn", Route: "purchase-returns", Table: "doc_purchase_returns",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	// A document without a number gets the next one of its yearly series (ВС-2026-00001).
	Number: entity.NumberRule{Prefix: "ВС"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
	// Changed in a closed month, it moves the cost sequence back.
	Sequence: entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy},
}

// PurchaseReturn gives goods of a goods receipt back.
type PurchaseReturn struct {
	entity.Document
	// GoodsReceiptID stays the same once the document is stored; the rest of the
	// header comes from it.
	GoodsReceiptID *id.ID    `db:"goods_receipt_id" json:"goodsReceiptId,omitempty" meta:"label:Приходная накладная,ref:goods_receipt" binding:"required"`
	SupplierID     id.ID     `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:counterparty,readOnly:true"`
	WarehouseID    *id.ID    `db:"warehouse_id" json:"warehouseId,omitempty" meta:"label:Со склада,ref:warehouse"`
	InputVAT       vat.Input `db:"input_vat" json:"inputVat" meta:"label:Входящий НДС,readOnly:true"`
	adjustments.Header
	Goods []adjustments.ReturnLine `db:"-" json:"goods" meta:"label:Товары"`
}

func (PurchaseReturn) EntityDefinition() entity.Definition { return Definition }

func (e *PurchaseReturn) GetDocumentType() string { return Definition.Name }

func (e *PurchaseReturn) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// SettlementParties returns the references used to validate settlements.
func (e *PurchaseReturn) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{
		OrganizationID: e.OrganizationID, ContractID: e.ContractID,
		CounterpartyID: e.SupplierID, CurrencyID: e.CurrencyID, ContractKind: settlement_parties.Supply,
	}
}

// Operation implements adjustments.Document.
func (e *PurchaseReturn) Operation() adjustments.Operation {
	op := adjustments.Operation{
		Side: settlements.Suppliers, Document: entity.NewTypedRef(Definition.Name, e.ID), Date: e.Date, Field: "goodsReceiptId",
		Header: &e.Header, Warehouse: &e.WarehouseID, Party: &e.SupplierID, Input: &e.InputVAT, Returns: &e.Goods,
	}
	if e.GoodsReceiptID != nil && !id.IsNil(*e.GoodsReceiptID) {
		op.Invoice = entity.NewTypedRef(settlements.GoodsReceipt, *e.GoodsReceiptID)
	}
	return op
}

// AnalyticsLines exposes line characteristics and series for validation.
func (e *PurchaseReturn) AnalyticsLines() []analytics.Line {
	lines := make([]analytics.Line, len(e.Goods))
	for i := range e.Goods {
		l := &e.Goods[i]
		lines[i] = analytics.Line{
			LineNo: l.LineNo, ItemID: l.ItemID, Quantity: l.Quantity,
			Characteristic: &l.CharacteristicID, Series: &l.SeriesID,
			RequireSeries: true, CheckSerialQty: true,
		}
	}
	return lines
}

// BinPlaces are the bins the lines name.
func (e *PurchaseReturn) BinPlaces() []bins.Place {
	warehouse := id.Nil()
	if e.WarehouseID != nil {
		warehouse = *e.WarehouseID
	}
	places := make([]bins.Place, len(e.Goods))
	for i := range e.Goods {
		places[i] = bins.Place{LineNo: e.Goods[i].LineNo, Warehouse: warehouse, Bin: &e.Goods[i].BinID}
	}
	return places
}

func (e *PurchaseReturn) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	return settlement_parties.ValidateOrganizationReference(e.OrganizationID)
}

// CanPost checks the document before posting; what is left of the invoice is
// adjustments.Rules.Check's.
func (e *PurchaseReturn) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if err := adjustments.CanPost(e); err != nil {
		return err
	}
	return e.Validate(ctx)
}

// RegisterMovements implements accumulation.Source.
func (e *PurchaseReturn) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	return adjustments.Move(e, out)
}

var (
	_ accumulation.Source  = (*PurchaseReturn)(nil)
	_ adjustments.Document = (*PurchaseReturn)(nil)
)
