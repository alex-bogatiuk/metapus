//go:build integration

package automationreport

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/variants"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/reporttest"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// executorDirectory is the executor's account: its permissions and security
// profile.
type executorDirectory struct {
	permissions []string
	profile     *security_profile.SecurityProfile
}

func (*executorDirectory) GetByID(context.Context, id.ID) (*auth.User, error) {
	return &auth.User{IsActive: true}, nil
}

func (*executorDirectory) LoadRoles(context.Context, id.ID) ([]auth.Role, error) { return nil, nil }
func (d *executorDirectory) LoadPermissions(context.Context, id.ID) ([]string, error) {
	return d.permissions, nil
}

func (d *executorDirectory) GetUserProfile(context.Context, id.ID) (*security_profile.SecurityProfile, error) {
	return d.profile, nil
}

func TestTypedRefScheduledReport(t *testing.T) {
	j := reporttest.New(t, "settlementDoc")
	uid := id.MustParse(j.User.UserID)
	ctx := j.DB.Context(j.User)
	_, err := j.Compiler.Execute(ctx, compiler.QueryRequest{Dataset: "journal"})
	require.Error(t, err)
	require.Equal(t, 500, apperror.GetHTTPStatus(err))
	require.ErrorContains(t, err, "reader")
	directory := &executorDirectory{permissions: j.User.Permissions}
	files := postgres.NewAutomationFileRepo()
	store := postgres.NewReportVariantRepo()
	gen := NewReportGenerator(j.Compiler, store, files, nil, readaccess.NewPrincipalLoader(directory, directory))
	keys := []string{"settlementDoc", "units"}
	variant := &variants.ReportVariant{ID: id.New(), DatasetKey: "journal", Name: "Вариант", Visibility: variants.VisibilityPersonal, AuthorID: &uid, Config: variants.VariantConfig{SelectedFields: keys, VisibleColumns: keys, GroupBy: keys[:1], AdvancedFilters: []filter.Item{{Field: keys[0], Operator: "eq", Value: j.Pair}}}}
	rule := &automations.Rule{ID: id.New(), ReportConfig: &automations.ReportActionConfig{ExecutorUserID: uid, VariantID: &variant.ID, DatasetKey: "journal", PeriodType: automations.PeriodToday}}
	_, err = j.DB.Pool.Exec(ctx, "insert into auth_users(id,email,password_hash) values($1,'report@test','test')", uid)
	require.NoError(t, err)
	_, err = j.DB.Pool.Exec(ctx, "insert into sys_automation_rules(id,name,event_type) values($1,'report','created')", rule.ID)
	require.NoError(t, err)
	require.NoError(t, store.Create(ctx, variant))
	q := compiler.QueryRequest{Select: keys, ExportColumns: keys, ExportGroupBy: keys[:1], AdvancedFilters: variant.Config.AdvancedFilters}
	want := reporttest.Cells(t, j.HTTP(t, "/export", q, 200))
	require.Len(t, want, 5)
	for k := range 3 {
		require.Equal(t, "Счёт N1 от 03.01.2026", want[k][0])
	}
	require.Equal(t, "17", want[3][1])
	require.Equal(t, "17", want[4][1])
	for _, label := range []string{"Счёт N1 от 03.01.2026", "объект типа «Счёт»"} {
		ref, err := gen.GenerateAndStore(ctx, rule, time.Now())
		require.NoError(t, err)
		require.NotNil(t, ref)
		require.Equal(t, 2, ref.RowCount)
		file, err := files.GetByID(ctx, id.MustParse(ref.FileID))
		require.NoError(t, err)
		got := reporttest.Cells(t, file.FileData)
		for k := range 3 {
			want[k][0] = label
		}
		require.Equal(t, want, got)
		directory.permissions = directory.permissions[:3]
	}
}
