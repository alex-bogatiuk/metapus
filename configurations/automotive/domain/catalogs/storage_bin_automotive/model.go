// Package storage_bin_automotive adds storage zones, rack/row/shelf coordinates
// and bin barcode to the base configuration's storage bins.
package storage_bin_automotive

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
)

// Zone classifies a storage bin by its role in the warehouse workflow.
type Zone string

const (
	ZoneReceiving Zone = "receiving"
	ZoneStorage   Zone = "storage"
	ZonePickup    Zone = "pickup"
	ZoneWorkshop  Zone = "workshop"
	ZoneDefect    Zone = "defect"
	ZoneTires     Zone = "tires"
)

// ZoneChoice describes a zone for metadata and UI.
type ZoneChoice struct {
	Value Zone
	Label string
}

// Zones lists all supported storage zones in display order.
var Zones = []ZoneChoice{
	{Value: ZoneReceiving, Label: "Приёмка"},
	{Value: ZoneStorage, Label: "Хранение"},
	{Value: ZonePickup, Label: "Выдача заказов"},
	{Value: ZoneWorkshop, Label: "Ремзона"},
	{Value: ZoneDefect, Label: "Брак"},
	{Value: ZoneTires, Label: "Шинный отель"},
}

// Valid reports whether z is empty or one of the supported storage zones.
func (z Zone) Valid() bool {
	if z == "" {
		return true
	}
	for _, choice := range Zones {
		if choice.Value == z {
			return true
		}
	}
	return false
}

// Label returns the human-readable Russian name of the zone.
func (z Zone) Label() string {
	for _, choice := range Zones {
		if choice.Value == z {
			return choice.Label
		}
	}
	return ""
}

// NormalizeBarcode trims and uppercases a bin barcode for search and storage.
func NormalizeBarcode(raw string) string {
	return strings.ToUpper(strings.TrimSpace(raw))
}

// StorageBinAutomotive extends trade's StorageBin with storage zone and coordinates.
type StorageBinAutomotive struct {
	Zone    Zone   `db:"zone" json:"zone" meta:"label:Зона хранения"`
	Rack    string `db:"rack" json:"rack" meta:"label:Стеллаж" binding:"omitempty,max=40"`
	Row     string `db:"row" json:"row" meta:"label:Ряд" binding:"omitempty,max=40"`
	Shelf   string `db:"shelf" json:"shelf" meta:"label:Полка" binding:"omitempty,max=40"`
	Barcode string `db:"barcode" json:"barcode" meta:"label:Штрихкод ячейки" binding:"omitempty,max=120"`
}

// Validate normalizes and checks the bin extension fields.
func (e *StorageBinAutomotive) Validate(context.Context) error {
	e.Zone = Zone(strings.TrimSpace(string(e.Zone)))
	if !e.Zone.Valid() {
		return apperror.NewValidation("Укажите допустимую зону хранения").WithDetail("field", "zone")
	}
	e.Rack = strings.TrimSpace(e.Rack)
	e.Row = strings.TrimSpace(e.Row)
	e.Shelf = strings.TrimSpace(e.Shelf)
	e.Barcode = NormalizeBarcode(e.Barcode)
	return nil
}
