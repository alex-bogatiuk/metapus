package metadata

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

func TestInspect_Recalc(t *testing.T) {
	type line struct {
		Quantity types.Quantity   `json:"quantity"`
		Price    types.MinorUnits `json:"price" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount"`
		Amount   types.MinorUnits `json:"amount" meta:"recalc:quantity*price"`
	}
	def := Inspect(struct {
		Lines []line `json:"lines"`
	}{}, "Sample", TypeDocument)

	columns := def.TableParts[0].Columns
	require.Equal(t, []string{"", "amount/quantity", "quantity*price"}, []string{columns[0].Recalc, columns[1].Recalc, columns[2].Recalc})
	require.Equal(t, [][]string{nil, {"amount"}, nil}, [][]string{columns[0].RecalcOn, columns[1].RecalcOn, columns[2].RecalcOn})
	require.False(t, columns[2].ReadOnly, "the user may type over the result")
}

func TestInspect_RefusesRecalcsAFormCannotWorkOut(t *testing.T) {
	for name, tt := range map[string]struct {
		model any
		want  string
	}{
		"syntax": {struct {
			Lines []struct {
				Amount types.MinorUnits `json:"amount" meta:"recalc:2*"`
			} `json:"lines"`
		}{}, "Sample.lines.amount: recalc"},
		"unknown column": {struct {
			Lines []struct {
				Amount types.MinorUnits `json:"amount" meta:"recalc:price*2"`
			} `json:"lines"`
		}{}, `"price" is not a numeric column`},
		"text column": {struct {
			Lines []struct {
				Note   string           `json:"note"`
				Amount types.MinorUnits `json:"amount" meta:"recalc:note*2"`
			} `json:"lines"`
		}{}, `"note" is not a numeric column`},
		"itself": {struct {
			Lines []struct {
				Amount types.MinorUnits `json:"amount" meta:"recalc:amount*2"`
			} `json:"lines"`
		}{}, "reads itself"},
		"read-only": {struct {
			Lines []struct {
				Price  types.MinorUnits `json:"price"`
				Amount types.MinorUnits `json:"amount" meta:"readOnly:true,recalc:price*2"`
			} `json:"lines"`
		}{}, "read-only or calculated"},
		"not a number": {struct {
			Lines []struct {
				Price types.MinorUnits `json:"price"`
				Note  string           `json:"note" meta:"recalc:price*2"`
			} `json:"lines"`
		}{}, "the column is not a number"},
		"trigger outside the formula": {struct {
			Lines []struct {
				Price  types.MinorUnits `json:"price"`
				Count  int              `json:"count"`
				Amount types.MinorUnits `json:"amount" meta:"recalc:price*2,recalcOn:count"`
			} `json:"lines"`
		}{}, "is not in the formula"},
		"trigger without a formula": {struct {
			Lines []struct {
				Amount types.MinorUnits `json:"amount" meta:"recalcOn:amount"`
			} `json:"lines"`
		}{}, "needs a formula"},
		"shown value the user may type over": {struct {
			Lines []struct {
				PackID id.ID          `json:"packId" meta:"ref:pack"`
				Ratio  types.Quantity `json:"ratio" meta:"from:packId.ratio"`
			} `json:"lines"`
		}{}, "must be read-only"},
		"shown value of no field": {struct {
			Lines []struct {
				PackID id.ID          `json:"packId" meta:"ref:pack"`
				Ratio  types.Quantity `json:"ratio" meta:"readOnly:true,from:packId"`
			} `json:"lines"`
		}{}, "expected a reference and its field"},
		"shown value of another line": {struct {
			Lines []struct {
				Ratio types.Quantity `json:"ratio" meta:"readOnly:true,from:packId.ratio"`
			} `json:"lines"`
		}{}, "is not a reference of the line"},
		"header": {struct {
			Amount types.MinorUnits `json:"amount" meta:"recalc:2*2"`
		}{}, "for the columns of a table part"},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() { require.Contains(t, recover(), tt.want) }()
			Inspect(tt.model, "Sample", TypeDocument)
		})
	}
}

func TestInspect_ClearOn(t *testing.T) {
	type line struct {
		RateID string           `json:"rateId"`
		Amount types.MinorUnits `json:"amount"`
		Tax    types.MinorUnits `json:"tax" meta:"clearOn:amount|rateId"`
	}
	def := Inspect(struct {
		Lines []line `json:"lines"`
	}{}, "Sample", TypeDocument)
	columns := def.TableParts[0].Columns
	require.Nil(t, columns[1].ClearOn)
	require.Equal(t, []string{"amount", "rateId"}, columns[2].ClearOn)

	for name, tt := range map[string]struct {
		model any
		want  string
	}{
		"unknown column": {struct {
			Lines []struct {
				Tax types.MinorUnits `json:"tax" meta:"clearOn:amount"`
			} `json:"lines"`
		}{}, `Sample.lines.tax: clearOn "amount": "amount" is not a column`},
		"itself": {struct {
			Lines []struct {
				Tax types.MinorUnits `json:"tax" meta:"clearOn:tax"`
			} `json:"lines"`
		}{}, "clears itself"},
		"read-only": {struct {
			Lines []struct {
				Amount types.MinorUnits `json:"amount"`
				Tax    types.MinorUnits `json:"tax" meta:"readOnly:true,clearOn:amount"`
			} `json:"lines"`
		}{}, "read-only or calculated"},
		"header": {struct {
			Tax types.MinorUnits `json:"tax" meta:"clearOn:amount"`
		}{}, "for the columns of a table part"},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() { require.Contains(t, recover(), tt.want) }()
			Inspect(tt.model, "Sample", TypeDocument)
		})
	}
}
