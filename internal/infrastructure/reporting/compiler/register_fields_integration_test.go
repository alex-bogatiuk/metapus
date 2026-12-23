//go:build integration

package compiler_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	reportcontract "github.com/alex-bogatiuk/metapus/internal/domain/reports/contract"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/tabular"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/registermeta"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type lotOperation string

func init() {
	metadata.RegisterEnum[lotOperation]([]metadata.EnumValue{{Value: "sale", Label: "Продажа"}, {Value: "return", Label: "Возврат"}})
}

type lotInvoice struct {
	ID     id.ID     `db:"id" json:"id" meta:"type:id"`
	Number string    `db:"number" json:"number"`
	Date   time.Time `db:"date" json:"date"`
}

func (i *lotInvoice) GetID() id.ID { return i.ID }

// A report over a register with a date, dimensions that may be empty and
// attributes: an empty value is NULL, an attribute is a column of the
// movements alone, an enumeration value comes with its label.
func TestRegisterReportDatesEmptyValuesAndAttributes(t *testing.T) {
	type movement struct {
		entity.MovementBase
		Lot       string          `db:"lot" json:"lot" meta:"label:Партия" register:"dimension"`
		Expires   types.Date      `db:"expires" json:"expires" meta:"label:Годен до" register:"dimension,optional"`
		Basis     entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:invoice" register:"dimension,optional"`
		Units     types.Quantity  `db:"units" json:"units" meta:"label:Количество" register:"resource"`
		Operation lotOperation    `db:"operation" json:"operation" meta:"label:Операция" register:"attribute"`
		Checked   types.Date      `db:"checked" json:"checked" meta:"label:Проверено" register:"attribute"`
	}
	reg := accumulation.New[movement](accumulation.Definition{Key: "lots", Label: "Партии", Table: "reg_lots", Kind: accumulation.Balances})
	reg.Bind(register_repo.NewAccumulationStore())
	reg.Schema().BindTypedRefs(func(path string, keys []string) []string {
		return metadata.ResolveRefNames(path, keys, map[string]string{"invoice": "Invoice"})
	}, map[string]string{"Invoice": "Счёт"})
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{
		"register:lots:read", "report:lots:read", "report:lots-moves:read", "invoice:read",
	}})
	invoice, doc := id.New(), id.New()
	_, err := db.Pool.Exec(ctx, migration.AccumulationDDL(reg.Schema())+`
CREATE TABLE doc_lot_invoices (id uuid PRIMARY KEY, number text NOT NULL, date timestamptz NOT NULL DEFAULT now(), deletion_mark boolean NOT NULL DEFAULT false)`)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, "INSERT INTO doc_lot_invoices (id, number) VALUES ($1, 'INV-1')", invoice)
	require.NoError(t, err)

	base := func() entity.MovementBase {
		return entity.NewMovementBase(doc, "Invoice", 1, time.Date(2026, 2, 3, 12, 0, 0, 0, time.UTC), entity.RecordTypeReceipt)
	}
	expires := types.NewDate(2026, 12, 31)
	set := posting.NewMovementSet()
	set.SetMovements(reg.Key(), []movement{
		{MovementBase: base(), Lot: "L1", Expires: expires, Basis: entity.NewTypedRef("Invoice", invoice), Units: 10000, Operation: "sale", Checked: types.NewDate(2026, 2, 1)},
		{MovementBase: base(), Lot: "L1", Expires: expires, Basis: entity.NewTypedRef("Invoice", invoice), Units: 20000, Operation: "return"},
		{MovementBase: base(), Lot: "L2", Units: 40000},
	})
	require.NoError(t, db.Tx.RunInTransaction(ctx, func(ctx context.Context) error { return reg.RecordFromSet(ctx, set) }))

	meta := metadata.NewRegistry()
	invoices := metadata.Inspect(lotInvoice{}, "Invoice", metadata.TypeDocument)
	invoices.Key, invoices.TableName, invoices.ReadPermission, invoices.RoutePrefix = "invoice", "doc_lot_invoices", "invoice:read", "invoices"
	invoices.Presentation.Singular = "Счёт"
	meta.Register(invoices)
	meta.Register(registermeta.Describe(reg.Schema(), []string{"Invoice"}))
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	reports := compiler.NewCompiler(meta, []*schema.Dataset{
		registerreport.Dataset("lots", "Партии", reg, schema.ViewBalances),
		registerreport.Dataset("lots-moves", "Движения партий", reg, schema.ViewMovements),
	}, postgres.NewAuthorizedReadService(meta, engine))
	ctx = reports.WithReader(ctx)

	execute := func(q compiler.QueryRequest) map[any]map[string]any {
		t.Helper()
		result, err := reports.Execute(ctx, q)
		require.NoError(t, err)
		rows := map[any]map[string]any{}
		for _, item := range result.Items {
			require.NotContains(t, rows, item["units"], "one row per sum")
			rows[item["units"]] = item
		}
		return rows
	}
	balances := compiler.QueryRequest{Dataset: "lots", Select: []string{"lot", "expires", "basis", "units"}}
	rows := execute(balances)
	require.Len(t, rows, 2)
	require.Equal(t, "2026-12-31", rows["3"]["expires"])
	require.Equal(t, entity.NewTypedRef("Invoice", invoice), rows["3"]["basis"])
	require.Contains(t, rows["4"], "expires")
	require.Nil(t, rows["4"]["expires"], "an empty date is NULL, not the first day of the calendar")
	require.Nil(t, rows["4"]["basis"])

	t.Run("filters", func(t *testing.T) {
		for _, tt := range []struct {
			item filter.Item
			want string
		}{
			{filter.Item{Field: "expires", Operator: filter.IsNull}, "4"},
			{filter.Item{Field: "expires", Operator: filter.IsNotNull}, "3"},
			{filter.Item{Field: "expires", Operator: filter.Equal, Value: "2026-12-31"}, "3"},
			{filter.Item{Field: "basis", Operator: filter.IsNull}, "4"},
		} {
			q := balances
			q.AdvancedFilters = []filter.Item{tt.item}
			got := execute(q)
			require.Len(t, got, 1, tt.item)
			require.Contains(t, got, tt.want, tt.item)
		}
	})

	t.Run("an attribute is no field of the balances", func(t *testing.T) {
		_, err := reports.Execute(ctx, compiler.QueryRequest{Dataset: "lots", Select: []string{"operation", "units"}})
		requireCode(t, err, 400)
	})

	t.Run("movements", func(t *testing.T) {
		got := execute(compiler.QueryRequest{Dataset: "lots-moves", Select: []string{"lot", "record_type", "operation", "checked", "units"}})
		require.Len(t, got, 3)
		require.Equal(t, "sale", got["1"]["operation"])
		require.Equal(t, "Продажа", got["1"]["operation"+tabular.LabelSuffix])
		require.Equal(t, "2026-02-01", got["1"]["checked"])
		require.Nil(t, got["2"]["checked"])
		require.Nil(t, got["4"]["operation"])
		require.NotContains(t, got["4"], "operation"+tabular.LabelSuffix)
		require.NotEmpty(t, got["1"]["record_type"+tabular.LabelSuffix], "the kind of a movement has a label too")

		meta, err := reports.ReadableMeta(ctx, "lots-moves")
		require.NoError(t, err)
		i := slices.IndexFunc(meta.Columns, func(c reportcontract.ReportColumn) bool { return c.Key == "operation" })
		require.GreaterOrEqual(t, i, 0)
		text, err := tabular.FormatCell(got["1"], meta.Columns[i])
		require.NoError(t, err)
		require.Equal(t, "Продажа", text, "a file shows the label")
		rows, err := tabular.BuildDisplayRows([]map[string]any{got["1"]}, []string{"operation"}, nil)
		require.NoError(t, err)
		require.Equal(t, "Продажа", rows[0].Label, "so does a group")
	})

	t.Run("drill-down", func(t *testing.T) {
		require.Equal(t, 2, requireReconciled(t, reports, ctx, balances))
		result, err := reports.DrillDown(ctx, compiler.DrillDownRequest{Query: balances, Column: "units", Row: drillRow(t, reports, ctx, "lots", rows["3"])})
		require.NoError(t, err)
		require.Len(t, result.Items, 2)
		operations := []any{result.Items[0]["operation"+tabular.LabelSuffix], result.Items[1]["operation"+tabular.LabelSuffix]}
		require.ElementsMatch(t, []any{"Продажа", "Возврат"}, operations, "a sum does not show an attribute, its movements do")
	})
}
