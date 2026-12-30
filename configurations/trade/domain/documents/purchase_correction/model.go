// Package purchase_correction is the correction of a receipt (Корректировка
// поступления): the quantity, the price and the VAT a goods receipt should have had.
package purchase_correction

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
	Key: "purchase_correction", Name: "PurchaseCorrection", Route: "purchase-corrections", Table: "doc_purchase_corrections",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	// A document without a number gets the next one of its yearly series (КП-2026-00001).
	Number: entity.NumberRule{Prefix: "КП"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
	// Changed in a closed month, it moves the cost sequence back.
	Sequence: entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy},
}

// PurchaseCorrection restates the lines of a goods receipt.
type PurchaseCorrection struct {
	entity.Document
	// GoodsReceiptID stays the same once the document is stored; the rest of the
	// header comes from it.
	GoodsReceiptID *id.ID    `db:"goods_receipt_id" json:"goodsReceiptId,omitempty" meta:"label:Приходная накладная,ref:goods_receipt" binding:"required"`
	SupplierID     id.ID     `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:counterparty,readOnly:true"`
	WarehouseID    *id.ID    `db:"warehouse_id" json:"warehouseId,omitempty" meta:"label:Склад,ref:warehouse,readOnly:true"`
	InputVAT       vat.Input `db:"input_vat" json:"inputVat" meta:"label:Входящий НДС,readOnly:true"`
	adjustments.Header
	Goods []adjustments.CorrectionLine `db:"-" json:"goods" meta:"label:Строки накладной"`
}

func (PurchaseCorrection) EntityDefinition() entity.Definition { return Definition }

func (e *PurchaseCorrection) GetDocumentType() string { return Definition.Name }

func (e *PurchaseCorrection) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// SettlementParties returns the references used to validate settlements.
func (e *PurchaseCorrection) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{
		OrganizationID: e.OrganizationID, ContractID: e.ContractID,
		CounterpartyID: e.SupplierID, CurrencyID: e.CurrencyID, ContractKind: settlement_parties.Supply,
	}
}

// Operation implements adjustments.Document.
func (e *PurchaseCorrection) Operation() adjustments.Operation {
	op := adjustments.Operation{
		Side: settlements.Suppliers, Document: entity.NewTypedRef(Definition.Name, e.ID), Date: e.Date, Field: "goodsReceiptId",
		Header: &e.Header, Warehouse: &e.WarehouseID, Party: &e.SupplierID, Input: &e.InputVAT, Corrections: &e.Goods,
	}
	if e.GoodsReceiptID != nil && !id.IsNil(*e.GoodsReceiptID) {
		op.Invoice = entity.NewTypedRef(settlements.GoodsReceipt, *e.GoodsReceiptID)
	}
	return op
}

// AnalyticsLines exposes line characteristics and series for validation.
func (e *PurchaseCorrection) AnalyticsLines() []analytics.Line {
	lines := make([]analytics.Line, len(e.Goods))
	for i := range e.Goods {
		l := &e.Goods[i]
		lines[i] = analytics.Line{
			LineNo: l.LineNo, ItemID: l.ItemID, Quantity: l.Quantity,
			Characteristic: &l.CharacteristicID, Series: &l.SeriesID,
			RequireSeries: true, AllowZeroOrOneSerial: true,
		}
	}
	return lines
}

// BinPlaces are the bins the lines name.
func (e *PurchaseCorrection) BinPlaces() []bins.Place {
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

func (e *PurchaseCorrection) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	return settlement_parties.ValidateOrganizationReference(e.OrganizationID)
}

// CanPost checks the document before posting; what is left of the invoice is
// adjustments.Rules.Check's.
func (e *PurchaseCorrection) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if err := adjustments.CanPost(e); err != nil {
		return err
	}
	return e.Validate(ctx)
}

// RegisterMovements implements accumulation.Source.
func (e *PurchaseCorrection) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	return adjustments.Move(e, out)
}

var (
	_ accumulation.Source  = (*PurchaseCorrection)(nil)
	_ adjustments.Document = (*PurchaseCorrection)(nil)
)
