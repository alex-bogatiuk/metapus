package jsoncodec_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/httpvalue"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/jsoncodec"
)

func TestPresentMarshalSemantics(t *testing.T) {
	t.Parallel()
	type row struct {
		ID      string                              `json:"id"`
		Flag    httpvalue.Present[bool]             `json:"flag,omitzero"`
		Count   httpvalue.Present[int]              `json:"count,omitzero"`
		Name    httpvalue.Present[string]           `json:"name,omitzero"`
		Amount  httpvalue.Present[types.MinorUnits] `json:"amount,omitzero"`
		Parent  httpvalue.Present[*id.ID]           `json:"parent,omitzero"`
		Ref     httpvalue.Present[entity.TypedRef]  `json:"ref,omitzero"`
		Ignored httpvalue.Present[string]           `json:"ignored,omitzero"`
	}
	uid := id.New()
	tests := []struct {
		name string
		give row
		want string
	}{
		{
			name: "omitted fields disappear",
			give: row{ID: "1"},
			want: `{"id":"1"}`,
		},
		{
			name: "included zero values and explicit nulls stay",
			give: row{
				ID:     "2",
				Flag:   httpvalue.PresentOf(false),
				Count:  httpvalue.PresentOf(0),
				Name:   httpvalue.PresentOf(""),
				Amount: httpvalue.PresentOf(types.MinorUnits(0)),
				Parent: httpvalue.PresentOf[*id.ID](nil),
				Ref:    httpvalue.PresentOf(entity.TypedRef{}),
			},
			want: `{"id":"2","flag":false,"count":0,"name":"","amount":"0","parent":null,"ref":null}`,
		},
		{
			name: "included non-zero values serialize normally",
			give: row{
				ID:     "3",
				Flag:   httpvalue.PresentOf(true),
				Count:  httpvalue.PresentOf(42),
				Name:   httpvalue.PresentOf("ok"),
				Amount: httpvalue.PresentOf(types.MinorUnits(1250)),
				Parent: httpvalue.PresentOf(&uid),
				Ref:    httpvalue.PresentOf(entity.TypedRef{Type: "item", ID: uid}),
			},
			want: `{"id":"3","flag":true,"count":42,"name":"ok","amount":"1250","parent":"` + uid.String() + `","ref":{"refType":"item","refId":"` + uid.String() + `"}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data, err := jsoncodec.Marshal(tt.give)
			require.NoError(t, err)
			require.JSONEq(t, tt.want, string(data))
		})
	}
}

func TestProjectedObjectMarshal(t *testing.T) {
	t.Parallel()
	var nilStr *string
	obj := httpvalue.ProjectedObject{
		{Name: "id", Value: "r1"},
		{Name: "flag", Value: false},
		{Name: "count", Value: 0},
		{Name: "text", Value: ""},
		{Name: "amount", Value: types.MinorUnits(0)},
		{Name: "note", Value: nilStr},
		{Name: "ref", Value: entity.TypedRef{}},
	}
	data, err := jsoncodec.Marshal(obj)
	require.NoError(t, err)
	require.JSONEq(t, `{"id":"r1","flag":false,"count":0,"text":"","amount":"0","note":null,"ref":null}`, string(data))

	// PresentType still exposes its wrapped element type for contract reflection.
	elem, ok := httpvalue.PresentElement(httpvalue.PresentType(reflect.TypeFor[*string]()))
	require.True(t, ok)
	require.Equal(t, reflect.TypeFor[*string](), elem)
}
