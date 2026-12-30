// Package sales_correction is the correction of a sale (Корректировка реализации): the
// quantity, the price and the VAT a goods issue should have had.
package sales_correction

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/adjustments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "sales_correction", Name: "SalesCorrection", Route: "sales-corrections", Table: "doc_sales_corrections",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	// A document without a number gets the next one of its yearly series (КР-2026-00001).
	Number: entity.NumberRule{Prefix: "КР"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
	// Changed in a closed month, it moves the cost sequence back.
	Sequence: entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy},
}

// SalesCorrection restates the lines of a goods issue.
type SalesCorrection struct {
	entity.Document
	// GoodsIssueID stays the same once the document is stored; the rest of the
	// header comes from it.
	GoodsIssueID *id.ID `db:"goods_issue_id" json:"goodsIssueId,omitempty" meta:"label:Расходная накладная,ref:goods_issue" binding:"required"`
	CustomerID   id.ID  `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty,readOnly:true"`
	PayerID      *id.ID `db:"payer_id" json:"payerId,omitempty" meta:"label:Плательщик,ref:counterparty,readOnly:true"`
	WarehouseID  *id.ID `db:"warehouse_id" json:"warehouseId,omitempty" meta:"label:Склад,ref:warehouse,readOnly:true"`
	adjustments.Header
	Goods []adjustments.CorrectionLine `db:"-" json:"goods" meta:"label:Строки накладной"`
}

func (SalesCorrection) EntityDefinition() entity.Definition { return Definition }

func (e *SalesCorrection) GetDocumentType() string { return Definition.Name }

func (e *SalesCorrection) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// SettlementParties returns the references used to validate settlements.
func (e *SalesCorrection) SettlementParties() settlement_parties.Parties {
	parties := settlement_parties.Parties{
		OrganizationID: e.OrganizationID, PayerID: e.PayerID, ContractID: e.ContractID,
		CounterpartyID: e.CustomerID, CurrencyID: e.CurrencyID, ContractKind: settlement_parties.Sale,
	}
	if e.PayerID != nil && !id.IsNil(*e.PayerID) {
		parties.CounterpartyID = *e.PayerID
	}
	return parties
}

// Operation implements adjustments.Document.
func (e *SalesCorrection) Operation() adjustments.Operation {
	op := adjustments.Operation{
		Side: settlements.Customers, Document: entity.NewTypedRef(Definition.Name, e.ID), Date: e.Date, Field: "goodsIssueId",
		Header: &e.Header, Warehouse: &e.WarehouseID, Party: &e.CustomerID, Payer: &e.PayerID, Corrections: &e.Goods,
	}
	if e.GoodsIssueID != nil && !id.IsNil(*e.GoodsIssueID) {
		op.Invoice = entity.NewTypedRef(settlements.GoodsIssue, *e.GoodsIssueID)
	}
	return op
}

// AnalyticsLines exposes line characteristics and series for validation.
func (e *SalesCorrection) AnalyticsLines() []analytics.Line {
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
func (e *SalesCorrection) BinPlaces() []bins.Place {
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

func (e *SalesCorrection) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	return settlement_parties.ValidateOrganizationReference(e.OrganizationID)
}

// CanPost checks the document before posting; what is left of the invoice is
// adjustments.Rules.Check's.
func (e *SalesCorrection) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if err := adjustments.CanPost(e); err != nil {
		return err
	}
	return e.Validate(ctx)
}

// RegisterMovements implements accumulation.Source.
func (e *SalesCorrection) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	return adjustments.Move(e, out)
}

var (
	_ accumulation.Source  = (*SalesCorrection)(nil)
	_ adjustments.Document = (*SalesCorrection)(nil)
)
