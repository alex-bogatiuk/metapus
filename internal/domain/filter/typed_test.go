package filter

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

func TestResolveTypedRef(t *testing.T) {
	a := entity.NewTypedRef("A", id.New())
	object := map[string]any{"refType": "A", "refId": a.ID.String()}
	check := func(kind ValueKind, op ComparisonType, give, want any) {
		t.Helper()
		spec := FieldSpec{Kind: kind}
		if spec.IsReferencePair() {
			spec.AllowedTypes = []string{"A"}
		}
		got, err := Resolve(Item{Field: "target", Operator: op, Value: give}, spec)
		if want == nil {
			require.Equal(t, 400, apperror.GetHTTPStatus(err), "%v %v", op, give)
			return
		}
		require.NoError(t, err)
		require.Equal(t, want, got.Value())
	}
	check(TypedRefValue, Equal, a, a)
	check(TypedRefValue, Equal, object, a)
	for _, op := range []ComparisonType{InList, NotInList} {
		check(TypedRefValue, op, []any{a, object}, []any{a, a})
		check(RefTypeValue, op, []string{"A"}, []any{"A"})
		for _, kind := range []ValueKind{TypedRefValue, RefTypeValue} {
			check(kind, op, []any{}, nil)
			check(kind, op, a, nil)
		}
		for _, kind := range []ValueKind{NativeValue, MoneyValue, QuantityValue, RawAmountValue, DateValue} {
			check(kind, op, []any{}, []any{})
		}
	}
	for _, give := range []any{entity.TypedRef{}, entity.TypedRef{Type: "A"}, entity.TypedRef{ID: a.ID}, entity.NewTypedRef("B", a.ID), map[string]any{"refType": "A"}, map[string]any{"refId": a.ID.String()}, map[string]any{"refType": "A", "refId": id.Nil().String()}, map[string]any{"refType": "A", "refId": "bad"}, map[string]any{"refType": "A", "refId": a.ID.String(), "extra": true}, []any{a}} {
		check(TypedRefValue, Equal, give, nil)
	}
	check(RefTypeValue, Equal, "B", nil)
	for _, op := range []ComparisonType{Contains, NotContains, Less, LessOrEqual, Greater, GreaterOrEqual, InHierarchy, NotInHierarchy} {
		check(TypedRefValue, op, a, nil)
		check(RefTypeValue, op, "A", nil)
	}
	for _, op := range []ComparisonType{IsNull, IsNotNull} {
		check(RefTypeValue, op, nil, nil)
	}
	for _, op := range []ComparisonType{InHierarchy, NotInHierarchy} {
		check(NativeValue, op, a.ID, a.ID)
		check(NativeValue, op, a.ID.String(), a.ID)
		for _, give := range []any{nil, "", "x", 1, id.Nil(), []any{a.ID.String()}, object} {
			check(NativeValue, op, give, nil)
		}
		for _, kind := range []ValueKind{MoneyValue, QuantityValue, RawAmountValue, DateValue} {
			check(kind, op, a.ID, nil)
		}
	}
}
