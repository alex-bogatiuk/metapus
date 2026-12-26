package compiler

import (
	"context"
	"testing"

	"github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/registermeta"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type wantedMovement struct {
	entity.MovementBase
	Lot      string         `db:"lot" json:"lot" register:"dimension"`
	Region   id.ID          `db:"region" json:"region" meta:"ref:region" register:"dimension"`
	Quantity types.Quantity `db:"quantity" json:"quantity" register:"resource"`
}

type heldMovement struct {
	entity.MovementBase
	Lot      string         `db:"lot" json:"lot" register:"dimension"`
	Region   id.ID          `db:"region" json:"region" meta:"ref:region" register:"dimension"`
	Shelf    id.ID          `db:"shelf" json:"shelf" meta:"ref:shelf" register:"dimension"`
	Quantity types.Quantity `db:"quantity" json:"quantity" register:"resource"`
}

type lackExecutor struct{}

func (lackExecutor) BuildQuery(ctx context.Context, _ map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	read := readpolicy.RegisterQuery{Columns: []string{"lot", "quantity"}}
	wanted, err := access.RegisterSource(ctx, "wanted", read)
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	held, err := access.RegisterSource(ctx, "held", read)
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	rows := wanted.Columns("lot", "quantity AS lack").SuffixExpr(squirrel.Expr("UNION ALL ?", held.Columns("lot", "-quantity")))
	return squirrel.Select().FromSelect(rows, "base"), nil
}

func combinedFixture() (*metadata.Registry, func() *schema.Dataset) {
	balances := func(key string, dimensions map[string]string) accumulation.Definition {
		return accumulation.Definition{Key: key, Label: key, Table: "reg_" + key, Kind: accumulation.Balances, RLSDimensions: dimensions}
	}
	wanted := accumulation.New[wantedMovement](balances("wanted", map[string]string{"region": "region"}))
	held := accumulation.New[heldMovement](balances("held", map[string]string{"region": "region", "shelf": "shelf"}))
	reg := metadata.NewRegistry()
	for _, key := range []string{"region", "shelf"} {
		reg.Register(metadata.EntityDef{Name: key, Key: key, TableName: "cat_" + key, Type: metadata.TypeCatalog})
	}
	reg.Register(registermeta.Describe(wanted.Schema(), nil))
	reg.Register(registermeta.Describe(held.Schema(), nil))
	return reg, func() *schema.Dataset {
		return registerreport.Combined("lack", "Не хватает", "lack", []string{"lot"},
			registerreport.Sum{Name: "want", Label: "Ждут", Registers: []registerreport.Register{wanted}},
			registerreport.Sum{Name: "lack", Label: "Не хватает", Registers: []registerreport.Register{wanted, held}})
	}
}

func TestBindCombinedRegisters(t *testing.T) {
	reg, valid := combinedFixture()
	ds := valid()
	require.NotPanics(t, func() { BindDataset(reg, ds) })
	both := []schema.FieldAccess{{Entity: "wanted", Fields: []string{"lot"}}, {Entity: "held", Fields: []string{"lot"}}}
	require.Equal(t, both, ds.FindField("lot").Access)
	require.Equal(t, []schema.FieldAccess{{Entity: "wanted", Fields: []string{"lot", "quantity"}}}, ds.FindField("want").Access)
	require.Equal(t, []schema.FieldAccess{{Entity: "wanted", Fields: []string{"lot", "quantity"}}, {Entity: "held", Fields: []string{"lot", "quantity"}}}, ds.FindField("lack").Access)

	for name, mutate := range map[string]func(*schema.Dataset){
		"no executor":  func(ds *schema.Dataset) { ds.ExecutorKey = "" },
		"one register": func(ds *schema.Dataset) { ds.Sources = ds.Sources[:1] },
		"twice":        func(ds *schema.Dataset) { ds.Sources = append(ds.Sources, ds.Sources[0]) },
		"another view": func(ds *schema.Dataset) { ds.Sources[1].View = schema.ViewTurnovers },
		"a table":      func(ds *schema.Dataset) { ds.Sources[1].View = "" },
		"another key":  func(ds *schema.Dataset) { ds.Sources[0].Key = "base" },
		"a relation": func(ds *schema.Dataset) {
			ds.Sources[0].Relations = []schema.SourceRelation{{Entity: "held", Alias: "h", Column: "lot"}}
		},
		"a period": func(ds *schema.Dataset) {
			ds.Filters = []schema.FilterDef{{Key: schema.ParamAsOfDate, Type: schema.FilterDate}}
		},
		"foreign dimension": func(ds *schema.Dataset) { ds.Fields[0].Name = "shelf" },
		"dimension of one":  func(ds *schema.Dataset) { ds.Fields[0].Access = ds.Fields[0].Access[:1] },
		"sum of nothing":    func(ds *schema.Dataset) { ds.Fields[2].Access = nil },
		"sum without rows": func(ds *schema.Dataset) {
			ds.Fields[2].Access = []schema.FieldAccess{{Entity: "held", Fields: []string{"quantity"}}}
		},
		"sum without quantity": func(ds *schema.Dataset) {
			ds.Fields[2].Access = []schema.FieldAccess{{Entity: "held", Fields: []string{"lot"}}}
		},
		"foreign access": func(ds *schema.Dataset) {
			ds.Fields[2].Access = append(ds.Fields[2].Access, schema.FieldAccess{Entity: "other", Fields: []string{"lot", "quantity"}})
		},
		"average": func(ds *schema.Dataset) { ds.Fields[2].Agg = schema.AggAvg },
	} {
		t.Run(name, func(t *testing.T) {
			ds := valid()
			mutate(ds)
			require.Panics(t, func() { BindDataset(reg, ds) })
		})
	}
}

// What a profile limits in one register limits the others, or the report is
// refused: it never adds up a part of a register.
func TestCombinedRegistersShareTheirLimits(t *testing.T) {
	reg, dataset := combinedFixture()
	c := NewCompiler(reg, []*schema.Dataset{dataset()}, postgres.NewAuthorizedReadService(reg, nil), map[string]readpolicy.DatasetExecutor{"lack": lackExecutor{}})
	reader := appctx.WithUser(context.Background(), &appctx.UserContext{UserID: id.New().String(), Permissions: []string{"report:lack:read", "register:wanted:read", "register:held:read"}})
	query := QueryRequest{Dataset: "lack", Select: []string{"lack"}}
	scoped := func(entity, dimension string, values ...string) context.Context {
		return security.WithDataScope(reader, &security.DataScope{EntityDimensions: map[string]map[string][]string{entity: {dimension: values}}})
	}

	for _, register := range []string{"wanted", "held"} {
		sql, args, err := buildSQL(c, scoped(register, "region", "north"), query)
		require.NoError(t, err)
		require.Equal(t, []any{"north", "north"}, args, sql)
	}
	_, args, err := buildSQL(c, security.WithDataScope(reader, &security.DataScope{Dimensions: map[string][]string{"region": {}}}), query)
	require.NoError(t, err)
	require.Empty(t, args)

	_, _, err = buildSQL(c, scoped("held", "shelf", "A"), query)
	var app *apperror.AppError
	require.ErrorAs(t, err, &app, "the wanted lots have no shelf")
	require.Equal(t, "REPORT_POLICY_UNSUPPORTED", app.Code)
	require.Equal(t, 403, app.HTTPStatus)
}

func buildSQL(c *Compiler, ctx context.Context, query QueryRequest) (string, []any, error) {
	qb, err := c.BuildQuery(ctx, query)
	if err != nil {
		return "", nil, err
	}
	return qb.ToSql()
}
