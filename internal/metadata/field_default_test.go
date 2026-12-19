package metadata

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

type defaultKind string

func TestInspect_FieldDefaults(t *testing.T) {
	RegisterEnum[defaultKind]([]EnumValue{{Value: "a", Label: "А"}, {Value: "b", Label: "Б"}})
	type line struct {
		Quantity types.Quantity `json:"quantity" meta:"label:Количество,default:1.5"`
	}
	type sample struct {
		Kind   defaultKind     `json:"kind" meta:"label:Вид,default:b"`
		Active bool            `json:"active" meta:"default:true"`
		Days   *int            `json:"days" meta:"default:-30"`
		Rate   decimal.Decimal `json:"rate" meta:"default:0.20"`
		Note   string          `json:"note" meta:"default:без НДС: 0"`
		Plain  string          `json:"plain" meta:"label:Без значения"`
		Lines  []line          `json:"lines"`
	}

	def := Inspect(sample{}, "Sample", TypeDocument)

	got := map[string]string{}
	for _, f := range def.Fields {
		got[f.Name] = f.Default
	}
	require.Equal(t, map[string]string{
		"kind": "b", "active": "true", "days": "-30", "rate": "0.20", "note": "без НДС: 0", "plain": "",
	}, got)
	require.Equal(t, "1.5", def.TableParts[0].Columns[0].Default)
}

func TestInspect_RefusesDefaultsAFormCannotWrite(t *testing.T) {
	RegisterEnum[defaultKind]([]EnumValue{{Value: "a", Label: "А"}, {Value: "b", Label: "Б"}})
	for name, model := range map[string]any{
		"unknown enum value": struct {
			Kind defaultKind `json:"kind" meta:"default:c"`
		}{},
		"boolean": struct {
			Active bool `json:"active" meta:"default:yes"`
		}{},
		"integer": struct {
			Days int `json:"days" meta:"default:1.5"`
		}{},
		"integer beyond JavaScript": struct {
			Days int64 `json:"days" meta:"default:9007199254740993"`
		}{},
		"number with exponent": struct {
			Share float64 `json:"share" meta:"default:1e3"`
		}{},
		"empty": struct {
			Note string `json:"note" meta:"default:"`
		}{},
		"money": struct {
			Price types.MinorUnits `json:"price" meta:"default:100"`
		}{},
		"raw amount": struct {
			Raw types.RawAmount `json:"raw" meta:"default:100"`
		}{},
		"reference": struct {
			UnitID id.ID `json:"unitId" meta:"default:x"`
		}{},
		"read-only": struct {
			State string `json:"state" meta:"readOnly:true,default:new"`
		}{},
		"calculated": struct {
			Days int `json:"days" meta:"calc:a+b,default:1"`
		}{},
	} {
		t.Run(name, func(t *testing.T) {
			require.Panics(t, func() { Inspect(model, "Sample", TypeCatalog) })
		})
	}
}
