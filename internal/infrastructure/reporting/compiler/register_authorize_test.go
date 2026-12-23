package compiler

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// TestRuntimeRefusesRegisterTables: a register reaches SQL only as a view.
// A dataset that skipped the bind check is refused when it is authorized,
// and the authorized reader never reads a register as rows by ID.
func TestRuntimeRefusesRegisterTables(t *testing.T) {
	reg, debts := registerFixture(t)
	reads := postgres.NewAuthorizedReadService(reg, nil)
	ctx := appctx.WithUser(context.Background(), &appctx.UserContext{UserID: id.New().String(), Permissions: []string{
		"report:debts:read", "register:debts:read", "document:invoice:read", "catalog:currency:read",
	}})

	valid := registerreport.Dataset("debts", "Долги", debts, schema.ViewBalances)
	plan, err := readpolicy.AuthorizeReport(ctx, reads, valid)
	require.NoError(t, err)
	view, _, ok := plan.RegisterView("base")
	require.True(t, ok)
	require.Equal(t, schema.ViewBalances, view)

	for name, mutate := range map[string]func(*schema.Dataset){
		"by table": func(ds *schema.Dataset) { ds.Sources[0].Entity, ds.Sources[0].View = "reg_debts_movements", "" },
		"table joined": func(ds *schema.Dataset) {
			ds.Sources = []schema.Source{{Key: "base", Entity: "invoice", Alias: "base", Relations: []schema.SourceRelation{{Entity: "reg_debts_movements", Alias: "d", Column: "id"}}}}
		},
		"no view":      func(ds *schema.Dataset) { ds.Sources[0].View = "" },
		"unknown view": func(ds *schema.Dataset) { ds.Sources[0].View = "totals" },
		"relation": func(ds *schema.Dataset) {
			ds.Sources[0].Relations = []schema.SourceRelation{{Entity: "currency", Alias: "c", Column: "currency_id"}}
		},
		"no alias": func(ds *schema.Dataset) { ds.Sources[0].Alias = " " },
		"twice":    func(ds *schema.Dataset) { ds.Sources = append(ds.Sources, ds.Sources[0]) },
		"joined register": func(ds *schema.Dataset) {
			ds.Sources = []schema.Source{{Key: "base", Entity: "invoice", Alias: "base", Relations: []schema.SourceRelation{{Entity: "debts", Alias: "d", Column: "id"}}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			ds := registerreport.Dataset("debts", "Долги", debts, schema.ViewBalances)
			mutate(ds)
			_, err := readpolicy.AuthorizeReport(ctx, reads, ds)
			require.Error(t, err)
			if name == "by table" || name == "table joined" || name == "joined register" || name == "no view" {
				require.ErrorContains(t, err, "register", "refused as a register, not for lack of rights")
			}
		})
	}

	for name, read := range map[string]func() error{
		"one":  func() error { _, err := reads.ReadOne(ctx, "debts", id.New()); return err },
		"none": func() error { _, err := reads.ReadIDs(ctx, "debts", nil); return err },
	} {
		err := read()
		require.Error(t, err, name)
		require.Equal(t, 403, apperror.GetHTTPStatus(err), name)
	}
	found, err := reads.SearchEntities(ctx, []readaccess.SearchTarget{{Key: "debts", SearchColumns: []string{"unknown"}}}, "L1", 10)
	require.NoError(t, err)
	require.Equal(t, [][]readaccess.Projection{nil}, found, "a register is not searched")
}
