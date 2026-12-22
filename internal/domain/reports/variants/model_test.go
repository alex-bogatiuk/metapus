package variants

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
)

func TestSavedVariantReadsFilterWithoutScale(t *testing.T) {
	const saved = `{"advancedFilters":[{"field":"quantity","fieldType":"number","operator":"eq","value":"922337203685477.5807","scale":10000}]}`
	var config VariantConfig
	require.NoError(t, json.Unmarshal([]byte(saved), &config))
	require.Equal(t, []filter.Item{
		{Field: "quantity", FieldType: "number", Operator: filter.Equal, Value: "922337203685477.5807"},
	}, config.AdvancedFilters)

	wire, err := json.Marshal(config.AdvancedFilters)
	require.NoError(t, err)
	require.JSONEq(t, `[{"field":"quantity","fieldType":"number","operator":"eq","value":"922337203685477.5807"}]`, string(wire))
}

func TestVariantKeepsItsViewAndPivot(t *testing.T) {
	author := uuid.New()
	variant := func(config VariantConfig) *ReportVariant {
		return &ReportVariant{DatasetKey: "trade-stock-balances", Name: "Остатки", Visibility: VisibilityPersonal, AuthorID: &author, Config: config}
	}
	ctx := context.Background()
	for _, config := range []VariantConfig{
		{},
		{View: ViewPivot, Pivot: &PivotLayout{Rows: "item_id__name", Columns: "warehouse_id__name", Measure: "quantity_closing"}},
		{View: ViewTable, Pivot: &PivotLayout{Rows: "item_id__name", Measure: "quantity_closing"}},
		{View: ViewChart},
		{Period: PeriodCurrentMonth},
	} {
		require.NoError(t, variant(config).Validate(ctx), "%+v", config)
	}
	for _, config := range []VariantConfig{
		{View: "kanban"},
		{Period: "last_week"},
		{Pivot: &PivotLayout{Measure: "quantity_closing"}},
		{Pivot: &PivotLayout{Rows: "item_id__name"}},
		{Pivot: &PivotLayout{Rows: "item_id__name", Columns: "item_id__name", Measure: "quantity_closing"}},
	} {
		require.Error(t, variant(config).Validate(ctx), "%+v", config)
	}

	var saved VariantConfig
	require.NoError(t, json.Unmarshal([]byte(`{"view":"pivot","pivot":{"rows":"item_id__name","measure":"quantity_closing"},"period":"current_month"}`), &saved))
	require.Equal(t, VariantConfig{View: ViewPivot, Pivot: &PivotLayout{Rows: "item_id__name", Measure: "quantity_closing"}, Period: PeriodCurrentMonth}, saved)
}
