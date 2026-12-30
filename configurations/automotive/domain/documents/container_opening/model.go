// Package container_opening records the first opening of a marked oil package.
// No warehouse or cost movements occur until the actual consumption.
package container_opening

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

var Definition = entity.Definition{
	Key: "container_opening", Name: "ContainerOpening", Table: "doc_container_openings", Route: "container-openings",
	Kind: entity.DocumentKind, Number: entity.NumberRule{Prefix: "ВТ"},
	RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
}

type ContainerOpening struct {
	entity.Document
	OrganizationID   *id.ID `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization" binding:"required"`
	WarehouseID      id.ID  `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" binding:"required"`
	BinID            *id.ID `db:"bin_id" json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin,ownedBy:warehouseId,option:storage_bins"`
	ItemID           id.ID  `db:"item_id" json:"itemId" meta:"label:Моторное масло,ref:item" binding:"required"`
	CharacteristicID *id.ID `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,option:item_characteristics"`
	SeriesID         *id.ID `db:"series_id" json:"seriesId,omitempty" meta:"label:Партия,ref:item_series,ownedBy:itemId,option:item_series"`
	MarkingCodes     string `db:"marking_codes" json:"markingCodes" meta:"label:Код Data Matrix,copy:false" binding:"required"`
}

func (ContainerOpening) EntityDefinition() entity.Definition { return Definition }
func (*ContainerOpening) GetDocumentType() string            { return Definition.Name }
func (d *ContainerOpening) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(d.OrganizationID)
}
func (d *ContainerOpening) Validate(ctx context.Context) error {
	if err := d.Document.Validate(ctx); err != nil {
		return err
	}
	if d.OrganizationID == nil || id.IsNil(*d.OrganizationID) || id.IsNil(d.WarehouseID) || id.IsNil(d.ItemID) || len(d.MarkingCodes) < 16 {
		return marking.Invalid("Выберите организацию, склад и масло. Отсканируйте код тары")
	}
	_, err := marking.Parse(d.MarkingCodes, marking.Oil, d.MarkingCodes[2:16])
	return err
}
func (d *ContainerOpening) CanPost(ctx context.Context) error {
	if err := d.Document.CanPost(ctx); err != nil {
		return err
	}
	return d.Validate(ctx)
}
func ref(key *id.ID) id.ID {
	if key != nil {
		return *key
	}
	return id.Nil()
}
func (d *ContainerOpening) Opening() marking.Line {
	return marking.Line{Action: marking.Open, Number: 1, Product: marking.Product{Organization: ref(d.OrganizationID), Item: d.ItemID, Characteristic: ref(d.CharacteristicID), Series: ref(d.SeriesID)}, From: marking.Location{Warehouse: d.WarehouseID, Bin: ref(d.BinID)}, Codes: d.MarkingCodes}
}
