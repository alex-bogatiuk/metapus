package metadata

import (
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

// Only types.Date is a calendar day; a time.Time keeps its time. Lists filter
// both by day.
func TestDatesAndMomentsAreDifferentTypes(t *testing.T) {
	t.Parallel()
	model := reflect.TypeFor[struct {
		At    time.Time
		Until *types.Date
	}]()
	for i, want := range []FieldType{TypeDatetime, TypeDate} {
		var def FieldDef
		mapFieldType(&def, model.Field(i), "Model")
		require.Equal(t, want, def.Type)
		require.Equal(t, "date", filterFieldType(def.Type))
	}
}
