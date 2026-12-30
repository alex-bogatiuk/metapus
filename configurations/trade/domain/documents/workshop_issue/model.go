// Package workshop_issue is the issue to the workshop (Выдача в цех): the
// goods and materials a work order takes from the warehouse before it is closed.
package workshop_issue

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/workshop"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "workshop_issue", Name: "WorkshopIssue", Route: "workshop-issues", Table: "doc_workshop_issues",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	// A document without a number gets the next one of its yearly series (ВЦ-2026-00001).
	Number: entity.NumberRule{Prefix: "ВЦ"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
	// What goes to the workshop and back takes its cost along.
	Sequence: entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy},
}

// WorkshopIssue gives the workshop goods for the lines of a work order.
type WorkshopIssue struct {
	plan *workshop.Plan
	entity.Document
	// OrganizationID is the work order's.
	OrganizationID *id.ID `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	// WorkOrderID stays the same once the document is stored.
	WorkOrderID *id.ID `db:"work_order_id" json:"workOrderId,omitempty" meta:"label:Заказ-наряд,ref:work_order" binding:"required"`
	WarehouseID id.ID  `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" binding:"required"`
	// RecipientID is the employee who took the goods: a performer of the work
	// order as a rule, but anyone may fetch them.
	RecipientID *id.ID      `db:"recipient_id" json:"recipientId,omitempty" meta:"label:Получил,ref:employee,copy:false"`
	Goods       []GoodsLine `db:"-" json:"goods" meta:"label:Детали и материалы"`
}

// GoodsLine is a row of the goods table part (doc_workshop_issues__goods).
// Several rows may name one line of the work order: the goods may lie in
// several bins.
type GoodsLine struct {
	LineID id.ID `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int   `db:"line_no" json:"lineNo" meta:"label:№"`
	// WorkOrderLine is the code of the work order's line of goods or materials;
	// left empty, it is found by the item when only one line has it.
	WorkOrderLine    *int           `db:"work_order_line" json:"workOrderLine,omitempty" meta:"label:Строка наряда,total:false"`
	ItemID           id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID         `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID         `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	MarkingCodes     string         `db:"marking_codes" json:"markingCodes" meta:"label:Коды Data Matrix,copy:false,clearOn:itemId|characteristicId|seriesId"`
	Quantity         types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество"`
	// BinID is the bin the goods are taken from; without one they lie outside the bins.
	BinID *id.ID `db:"bin_id" json:"binId,omitempty" meta:"label:Из ячейки,ref:storage_bin,ownedBy:warehouseId,option:storage_bins"`
}

func (WorkshopIssue) EntityDefinition() entity.Definition { return Definition }

func (e *WorkshopIssue) GetDocumentType() string { return Definition.Name }

func (e *WorkshopIssue) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// SettlementParties names the organization to check; the document settles
// nothing.
func (e *WorkshopIssue) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{OrganizationID: e.OrganizationID}
}

// SetOrganizationID assigns the default organization by value.
func (e *WorkshopIssue) SetOrganizationID(organization id.ID) { e.OrganizationID = &organization }

// BinPlaces are the bins the lines name.
func (e *WorkshopIssue) BinPlaces() []bins.Place {
	places := make([]bins.Place, len(e.Goods))
	for i := range e.Goods {
		places[i] = bins.Place{LineNo: e.Goods[i].LineNo, Warehouse: e.WarehouseID, Bin: &e.Goods[i].BinID}
	}
	return places
}

// AnalyticsLines exposes lines for characteristic and series validation.
func (e *WorkshopIssue) AnalyticsLines() []analytics.Line {
	lines := make([]analytics.Line, len(e.Goods))
	for i := range e.Goods {
		l := &e.Goods[i]
		lines[i] = analytics.Line{
			LineNo:         l.LineNo,
			ItemID:         l.ItemID,
			Quantity:       l.Quantity,
			Characteristic: &l.CharacteristicID,
			Series:         &l.SeriesID,
			RequireSeries:  true,
			CheckSerialQty: true,
		}
	}
	return lines
}

// Operation implements workshop.Document.
func (e *WorkshopIssue) Operation() workshop.Operation {
	op := workshop.Operation{
		Document: e.ID, Date: e.Date, WorkOrder: e.WorkOrderID, Warehouse: e.WarehouseID, Organization: &e.OrganizationID,
		Lines: make([]workshop.Line, len(e.Goods)),
	}
	for i := range e.Goods {
		l := &e.Goods[i]
		op.Lines[i] = workshop.Line{
			LineNo: l.LineNo, Code: &l.WorkOrderLine, ItemID: l.ItemID,
			CharacteristicID: l.CharacteristicID, SeriesID: l.SeriesID,
			Quantity: l.Quantity, BinID: l.BinID,
		}
	}
	return op
}

// Person implements workshop.Document.
func (e *WorkshopIssue) Person() workshop.Person {
	return workshop.Person{Employee: &e.RecipientID, Field: "recipientId", Label: "Получил"}
}

// Follow implements workshop.Document.
func (e *WorkshopIssue) Follow(plan *workshop.Plan) { e.plan = plan }

// Draft is what a fill completes.
func (e *WorkshopIssue) Draft() workshop.Draft {
	return workshop.Draft{WorkOrder: e.WorkOrderID, Warehouse: &e.WarehouseID, Organization: &e.OrganizationID, Fill: func(lines []workshop.Filled) {
		e.Goods = make([]GoodsLine, len(lines))
		for i, l := range lines {
			e.Goods[i] = GoodsLine{
				LineID: id.New(), LineNo: i + 1, WorkOrderLine: new(l.Code), ItemID: l.ItemID,
				CharacteristicID: analytics.CopyPtr(l.CharacteristicID), SeriesID: analytics.CopyPtr(l.SeriesID),
				Quantity: l.Quantity, BinID: l.BinID,
			}
		}
	}}
}

func (e *WorkshopIssue) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	if e.WorkOrderID == nil || id.IsNil(*e.WorkOrderID) {
		return apperror.NewValidation("Выберите заказ-наряд").WithDetail("field", "workOrderId")
	}
	for i, line := range e.Goods {
		if !line.Quantity.IsPositive() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: количество должно быть больше нуля", line.LineNo)).WithDetail("field", fmt.Sprintf("goods[%d].quantity", i))
		}
	}
	return nil
}

// CanPost checks the document before posting; whether the
// work order needs the goods is workshop.Prepare's check, and whether the
// warehouse has them the registers'.
func (e *WorkshopIssue) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if id.IsNil(e.WarehouseID) {
		return apperror.NewValidation("Укажите склад").WithDetail("field", "warehouseId")
	}
	if len(e.Goods) == 0 {
		return apperror.NewValidation("Добавьте в документ хотя бы одну строку")
	}
	return e.Validate(ctx)
}

// RegisterMovements takes the goods from the warehouse and gives them to the
// workshop.
func (e *WorkshopIssue) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	return workshop.Move(e.Operation(), e.plan, out)
}

var (
	_ accumulation.Source                            = (*WorkshopIssue)(nil)
	_ workshop.Document                              = (*WorkshopIssue)(nil)
	_ bins.Document                                  = (*WorkshopIssue)(nil)
	_ settlement_parties.DefaultOrganizationDocument = (*WorkshopIssue)(nil)
)
