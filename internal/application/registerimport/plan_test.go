package registerimport

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

type importReferenceRow struct {
	information.RecordBase
	Target id.ID  `db:"target_id" json:"targetId" meta:"ref:target" register:"dimension"`
	Value  string `db:"value" json:"value" register:"resource"`
}

func TestPlanRequiresCatalogReference(t *testing.T) {
	register := information.New[importReferenceRow](information.Definition{
		Key: "probe", Table: "reg_probe", Label: "Проверка", Mode: information.Independent, Periodicity: information.NonPeriodic, Import: true,
	})
	ctx := appctx.WithUser(t.Context(), &appctx.UserContext{UserID: id.New().String(), IsAdmin: true})
	tests := []struct {
		name    string
		give    string
		catalog bool
		want    int
	}{
		{name: "catalog", give: "cat_targets", catalog: true},
		{name: "document", give: "doc_targets", want: 422},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loader := Loader{Registers: []information.Declared{register}, Catalog: func(string) (string, bool) { return tt.give, tt.catalog }}
			params := Params{Register: register.Key(), Mode: Upsert, Columns: []FileColumn{{Header: "Цель", Column: "target_id"}}}
			plan, err := loader.plan(ctx, params)
			if tt.want != 0 {
				require.Equal(t, tt.want, apperror.GetHTTPStatus(err))
				return
			}
			require.NoError(t, err)
			require.Equal(t, "cat_targets", plan.Fields[0].RefTable)
		})
	}
}

type stubOptionsRepo struct{ stored map[string]bool }

func (r stubOptionsRepo) Stored(context.Context) (map[string]bool, error) { return r.stored, nil }
func (r stubOptionsRepo) StoredHeld(context.Context) (map[string]bool, error) {
	return r.stored, nil
}
func (r stubOptionsRepo) WithWriteLock(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}
func (r stubOptionsRepo) Set(context.Context, string, bool, *id.ID) error { return nil }

func TestPlanRejectsHiddenDimensionOption(t *testing.T) {
	register := information.New[importReferenceRow](information.Definition{
		Key: "probe", Table: "reg_probe", Label: "Проверка", Mode: information.Independent, Periodicity: information.NonPeriodic, Import: true,
	})
	opt := options.NewOption("probe_target", "Цель")
	repo := &stubOptionsRepo{stored: map[string]bool{"probe_target": false}}
	fields := options.NewFields(options.NewService([]options.Declared{{Option: opt, Layer: options.LayerBase}}, repo, nil), []options.Field{
		{Entity: register.Key(), Name: "target_id", Column: "target_id", Option: opt.Key()},
	})
	base := appctx.WithUser(t.Context(), &appctx.UserContext{UserID: id.New().String(), IsAdmin: true})
	ctx, err := fields.Bind(base)
	require.NoError(t, err)

	loader := Loader{Registers: []information.Declared{register}, Catalog: func(string) (string, bool) { return "cat_targets", true }}
	params := Params{Register: register.Key(), Mode: Upsert, Columns: []FileColumn{{Header: "Цель", Column: "target_id"}}}
	_, err = loader.plan(ctx, params)
	require.Equal(t, http.StatusBadRequest, apperror.GetHTTPStatus(err))
	require.ErrorContains(t, err, "Для загрузки нужны все измерения регистра")

	repo.stored["probe_target"] = true
	rebound, err := fields.Rebind(ctx)
	require.NoError(t, err)
	plan, err := loader.plan(rebound, params)
	require.NoError(t, err)
	require.Equal(t, "cat_targets", plan.Fields[0].RefTable)
}

func TestDateCells(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		text     string
		required bool
		want     any
		message  string
	}{
		{text: "01.06.2026", want: day},
		{text: "2026-06-01", want: day},
		{text: "", want: time.Time{}},
		{text: "", required: true, message: "Обязательное значение"},
		{text: "31.06.2026", message: "Некорректная дата"},
		{text: "2026-06-01T00:00:00Z", message: "Некорректная дата"},
	} {
		got, message := Plan{}.parseCell(Field{Type: registers.FieldDate, Required: tt.required}, tt.text)
		require.Equal(t, tt.message, message, tt.text)
		if message == "" {
			require.True(t, tt.want.(time.Time).Equal(got.(time.Time)), "%q: %v", tt.text, got)
		}
	}
}
