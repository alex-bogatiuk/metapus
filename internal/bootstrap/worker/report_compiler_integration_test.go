//go:build integration

package worker

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/authjwt"
	automationreport "github.com/alex-bogatiuk/metapus/internal/infrastructure/automation/reporting"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/security_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

type reportTenantRegistry struct {
	tenant.Registry
	entry *tenant.Tenant
}

func (r reportTenantRegistry) GetByID(_ context.Context, tenantID string) (*tenant.Tenant, error) {
	if tenantID != r.entry.ID {
		return nil, tenant.ErrTenantNotFound
	}
	return r.entry, nil
}

const (
	itemOfA = "PROBE-A"
	itemOfB = "PROBE-B"
)

// reportFixture is a tenant with one probe item for each of merchants A and
// B, the server's HTTP router and the worker's automation engine.
type reportFixture struct {
	db                   *testsupport.SecurityTenant
	ctx                  context.Context
	entry                *tenant.Tenant
	router               http.Handler
	engine               *automation.Engine
	tokens               *authjwt.JWTService
	sessions             *auth_repo.SessionRepo
	roleID               id.ID
	merchantA, merchantB id.ID
}

type reportReader struct{ userID, sessionID id.ID }

func newReportFixture(t *testing.T) *reportFixture {
	t.Helper()
	db := testsupport.NewSecurityTenants(t)[0]
	conn := db.Pool.Config().ConnConfig
	entry := &tenant.Tenant{ID: db.ID.String(), DBHost: conn.Host, DBPort: int(conn.Port), DBName: conn.Database, Status: tenant.StatusActive}
	f := &reportFixture{db: db, entry: entry, ctx: tenant.WithTenant(tenant.WithTxManager(t.Context(), db.Tx), entry),
		roleID: id.New(), merchantA: id.New(), merchantB: id.New()}
	factories := configuration.Compose(none.New(), registerProbe)
	sqlDB := stdlib.OpenDBFromPool(db.Pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	_, err := migration.SyncPermissions(f.ctx, sqlDB, factories.Permissions())
	require.NoError(t, err)

	_, err = db.Pool.Exec(f.ctx, `CREATE TABLE cat_report_probe_items (code text NOT NULL, merchant_id uuid NOT NULL, deletion_mark boolean NOT NULL DEFAULT false)`)
	require.NoError(t, err)
	f.exec(t, `INSERT INTO cat_report_probe_items (code,merchant_id) VALUES ($1,$2),($3,$4)`, 2, itemOfA, f.merchantA, itemOfB, f.merchantB)
	f.exec(t, `INSERT INTO auth_roles (id,code,name,description) VALUES ($1,'report_reader','Report reader','')`, 1, f.roleID)
	for _, permission := range []string{probeDataset.Permission, probeSourcePermission()} {
		f.exec(t, `INSERT INTO auth_role_permissions (role_id,permission_id) SELECT $1,id FROM auth_permissions WHERE code=$2`, 1, f.roleID, permission)
	}

	policies, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	log, err := logger.New(logger.Config{Level: "error"})
	require.NoError(t, err)
	cfg := tenantdb.DefaultManagerConfig()
	cfg.DBUser, cfg.DBPassword = conn.User, conn.Password
	cfg.StatusCheckPeriod = 0 // the fixture registry knows one tenant by ID only
	manager := tenantdb.NewManager(cfg, reportTenantRegistry{entry: entry}, entry.Schema(), log)
	t.Cleanup(manager.Close)
	f.tokens = authjwt.NewJWTService(authjwt.DefaultJWTConfig("report integration test"))
	f.sessions = auth_repo.NewSessionRepo()
	f.router = v1.NewRouter(v1.RouterConfig{
		Logger: log, TenantManager: manager, Registry: factories, PolicyEngine: policies, Numerator: numerator.Noop(),
		ProfileProvider: security_profile.NewCachedProfileProvider(security_repo.NewProfileRepo(), time.Minute, 4),
		JWTValidator:    auth.NewAccessTokenValidator(f.tokens, f.sessions, nil),
	})
	worker := &MultiTenantWorker{factories: factories}
	f.engine, err = worker.buildAutomationEngine(policies)
	require.NoError(t, err)
	return f
}

func probeSourcePermission() string { return probeCatalog.Permission() + ":read" }

func (f *reportFixture) exec(t *testing.T, query string, rows int64, args ...any) {
	t.Helper()
	tag, err := f.db.Pool.Exec(f.ctx, query, args...)
	require.NoError(t, err)
	require.Equal(t, rows, tag.RowsAffected())
}

// reader is a non-admin user with the report and source permissions. A nil
// profile leaves the user without a security profile; a non-nil one, even
// empty, limits the merchant dimension to it.
func (f *reportFixture) reader(t *testing.T, profile []id.ID) reportReader {
	t.Helper()
	r := reportReader{userID: id.New(), sessionID: id.New()}
	f.exec(t, `INSERT INTO auth_users (id,email,password_hash,first_name,last_name) VALUES ($1,$2,'unused','Report','Reader')`, 1, r.userID, f.email(r))
	f.exec(t, `INSERT INTO auth_user_roles (user_id,role_id) VALUES ($1,$2)`, 1, r.userID, f.roleID)
	if profile != nil {
		profileID := id.New()
		allowed := make([]string, 0, len(profile))
		for _, merchant := range profile {
			allowed = append(allowed, merchant.String())
		}
		f.exec(t, `INSERT INTO auth_security_profiles (id,code,name,description) VALUES ($1,$2,'Merchant reader','')`, 1, profileID, "reader_"+id.Compact(profileID))
		f.exec(t, `INSERT INTO auth_security_profile_dimensions (profile_id,dimension_name,allowed_ids) VALUES ($1,'merchant',$2)`, 1, profileID, allowed)
		f.exec(t, `INSERT INTO auth_user_security_profiles (user_id,profile_id) VALUES ($1,$2)`, 1, r.userID, profileID)
	}
	f.exec(t, `INSERT INTO auth_sessions (id,user_id,user_auth_version,policy_version,expires_at)
		SELECT $1,u.id,u.auth_version,p.version,now()+interval '1 hour' FROM auth_users u CROSS JOIN auth_policy_state p WHERE u.id=$2`, 1, r.sessionID, r.userID)
	return r
}

func (f *reportFixture) email(r reportReader) string {
	return "reader-" + id.Compact(r.userID) + "@example.test"
}

func (f *reportFixture) runHTTP(t *testing.T, r reportReader) *httptest.ResponseRecorder {
	t.Helper()
	state, err := f.sessions.GetSessionState(f.ctx, r.userID, r.sessionID)
	require.NoError(t, err)
	perms, err := auth_repo.NewUserRepo().LoadPermissions(f.ctx, r.userID)
	require.NoError(t, err)
	token, _, err := f.tokens.GenerateAccessToken(r.userID.String(), f.entry.ID, r.sessionID.String(), f.email(r), state.UserAuthVersion, state.PolicyVersion, []string{"report_reader"}, perms, false, nil)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/reports/"+probeDataset.Key, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Tenant-ID", f.entry.ID)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

// httpItems returns the item codes the report shows the reader over HTTP.
func (f *reportFixture) httpItems(t *testing.T, r reportReader) []string {
	t.Helper()
	rec := f.runHTTP(t, r)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var result compiler.QueryResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	items := []string{}
	for _, item := range result.Items {
		items = append(items, item["code"].(string))
	}
	return items
}

func (f *reportFixture) schedule(t *testing.T, r reportReader) *automations.Rule {
	t.Helper()
	rule, err := postgres.NewAutomationRuleRepo().Create(f.ctx, automations.CreateRuleRequest{RuleSettings: automations.RuleSettings{
		Name: "Extension report", TriggerType: automations.TriggerScheduled, EventType: "cron:0 9 * * *",
		ReactionType: automations.ReactionGenerateReport, NotifSeverity: "info", MessageFormat: "text", IsActive: true,
		// An empty report is delivered too, so every run leaves an XLSX to read.
		ReportConfig: &automations.ReportActionConfig{ExecutorUserID: r.userID, DatasetKey: probeDataset.Key, PeriodType: automations.PeriodAsOfNow, IncludeEmptyReport: true},
	}})
	require.NoError(t, err)
	return rule
}

// scheduledItems runs the rule once and returns the item codes in its XLSX.
func (f *reportFixture) scheduledItems(t *testing.T, rule *automations.Rule) []string {
	t.Helper()
	require.NoError(t, f.engine.HandleScheduledReportRule(f.ctx, *rule, time.Now(), nil))
	var data []byte
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT file_data FROM sys_automation_files WHERE rule_id=$1 ORDER BY created_at DESC LIMIT 1`, rule.ID).Scan(&data))
	book, err := excelize.OpenReader(bytes.NewReader(data))
	require.NoError(t, err)
	t.Cleanup(func() { _ = book.Close() })
	rows, err := book.GetRows(book.GetSheetName(0))
	require.NoError(t, err)
	items := []string{}
	for _, row := range rows {
		if len(row) > 0 && strings.HasPrefix(row[0], "PROBE-") {
			items = append(items, row[0])
		}
	}
	return items
}

func TestExtensionReportHTTPAndScheduledAccess(t *testing.T) {
	f := newReportFixture(t)
	reader := f.reader(t, nil)
	rule := f.schedule(t, reader)
	require.ElementsMatch(t, []string{itemOfA, itemOfB}, f.httpItems(t, reader))
	require.ElementsMatch(t, []string{itemOfA, itemOfB}, f.scheduledItems(t, rule))

	sourcePermission := probeSourcePermission()
	f.exec(t, `DELETE FROM auth_role_permissions WHERE role_id=$1 AND permission_id=(SELECT id FROM auth_permissions WHERE code=$2)`, 1, f.roleID, sourcePermission)
	rec := f.runHTTP(t, reader)
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	var denied apperror.AppError
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &denied))
	require.Equal(t, sourcePermission, denied.Details["required_permission"])
	err := f.engine.HandleScheduledReportRule(f.ctx, *rule, time.Now(), nil)
	require.True(t, apperror.IsForbidden(err), "expected a source permission error, got %v", err)
	jobError, _ := apperror.AsAppError(err)
	require.Equal(t, sourcePermission, jobError.Details["required_permission"])
	var fileCount int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM sys_automation_files WHERE rule_id=$1`, rule.ID).Scan(&fileCount))
	require.Equal(t, 1, fileCount)
}

// The rows of an ERP report come from the reader's security profile, the same
// over HTTP and in a scheduled XLSX.
func TestExtensionReportRowsFollowTheSecurityProfile(t *testing.T) {
	f := newReportFixture(t)
	for _, tc := range []struct {
		name    string
		profile []id.ID
		want    []string
	}{
		{"profile A", []id.ID{f.merchantA}, []string{itemOfA}},
		{"profile A and B", []id.ID{f.merchantA, f.merchantB}, []string{itemOfA, itemOfB}},
		{"explicitly empty profile", []id.ID{}, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := f.reader(t, tc.profile)
			require.ElementsMatch(t, tc.want, f.httpItems(t, reader), "over HTTP")
			require.ElementsMatch(t, tc.want, f.scheduledItems(t, f.schedule(t, reader)), "in the scheduled XLSX")
		})
	}
}

// A report rule on an entity event sends the XLSX, and its failed delivery is
// sent again from the history together with the file while the file is stored.
func TestEventReportDeliveryAndReplayCarryTheFile(t *testing.T) {
	f := newReportFixture(t)
	reader := f.reader(t, nil)
	accountID, channelID := id.New(), id.New()
	f.exec(t, `INSERT INTO sys_automation_accounts (id,name,account_type) VALUES ($1,'Probe','slack')`, 1, accountID)
	f.exec(t, `INSERT INTO sys_automation_channels (id,name,account_id) VALUES ($1,'Probe',$2)`, 1, channelID, accountID)
	rule, err := postgres.NewAutomationRuleRepo().Create(f.ctx, automations.CreateRuleRequest{RuleSettings: automations.RuleSettings{
		Name: "Report on posting", TriggerType: automations.TriggerEntityEvent, EventType: "posted",
		ReactionType: automations.ReactionGenerateReport, ActionTemplate: "{{ .doc.number }}", NotifSeverity: "info", MessageFormat: "text", IsActive: true,
		Subscribers:  []automations.SubscriberInput{{SubscriberType: automations.SubChannel, ChannelID: &channelID, DeliveryMethod: "ui_notification"}},
		ReportConfig: &automations.ReportActionConfig{ExecutorUserID: reader.userID, DatasetKey: probeDataset.Key, PeriodType: automations.PeriodToday},
	}})
	require.NoError(t, err)

	adapter := &reportAdapter{err: errors.New("channel is down")}
	policies, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	accounts, files, histories := postgres.NewAutomationAccountRepo(), postgres.NewAutomationFileRepo(), postgres.NewAutomationHistoryRepo()
	engine, err := automation.NewEngine(postgres.NewAutomationRuleRepo(), histories, accounts, accounts, postgres.NewAutomationChannelRepo(), map[string]automation.Adapter{"slack": adapter}, nil)
	require.NoError(t, err)
	worker := &MultiTenantWorker{factories: configuration.Compose(none.New(), registerProbe)}
	engine.SetReportGenerator(automationreport.NewReportGenerator(worker.reportCompiler(policies), postgres.NewReportVariantRepo(), files, nil,
		readaccess.NewPrincipalLoader(auth_repo.NewUserRepo(), security_repo.NewProfileRepo())), nil)
	handler := newOutboxHandler(engine, logger.Default(), nil)

	// The event was written yesterday and is handled now.
	created := time.Now().UTC().AddDate(0, 0, -1)
	event := &postgres.OutboxMessage{ID: id.New(), AggregateType: "probe", AggregateID: id.New(), EventType: "posted", CreatedAt: created, Payload: []byte(`{"entityType":"probe","doc":{"number":"INV-1"}}`)}
	require.ErrorIs(t, handler.Handle(f.ctx, event), adapter.err)
	require.Len(t, adapter.files, 1)
	require.Equal(t, probeDataset.Key+"_"+created.Format("2006-01-02")+".xlsx", adapter.files[0][0].FileName)
	require.Contains(t, adapter.texts[0], "INV-1")

	failed := automations.HistoryError
	filter := automations.HistoryFilter{RuleID: &rule.ID, Status: &failed}
	replayable, err := histories.ListReplayableIDs(f.ctx, filter, 10)
	require.NoError(t, err)
	require.Len(t, replayable, 1)

	api := gin.New()
	api.Use(middleware.ErrorHandler())
	handlers.NewAutomationHistoryHandler(handlers.NewBaseHandler(), histories, files).RegisterRoutes(api.Group(""))
	replay := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		err := f.db.Tx.RunInTransaction(f.ctx, func(ctx context.Context) error {
			api.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/automation-history/"+path, http.NoBody))
			return nil
		})
		require.NoError(t, err)
		return rec
	}
	rec := replay(replayable[0].String() + "/replay")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var queued postgres.OutboxMessage
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT aggregate_type,aggregate_id,event_type,payload,created_at FROM sys_outbox WHERE aggregate_type='automation_history'`).
		Scan(&queued.AggregateType, &queued.AggregateID, &queued.EventType, &queued.Payload, &queued.CreatedAt))
	adapter.err = nil
	require.NoError(t, handler.Handle(f.ctx, &queued))
	require.Len(t, adapter.files, 2)
	require.Equal(t, adapter.files[0], adapter.files[1])
	require.Equal(t, adapter.texts[0], adapter.texts[1])

	// Without the file the delivery can no longer be repeated, one by one or in bulk.
	f.exec(t, `DELETE FROM sys_automation_files WHERE rule_id=$1`, 1, rule.ID)
	rec = replay(replayable[0].String() + "/replay")
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "Файл отчёта уже удалён")
	rec = replay("batch-replay?ruleId=" + rule.ID.String())
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.JSONEq(t, `{"queued":0}`, rec.Body.String())
	require.NoError(t, handler.Handle(f.ctx, &queued), "a replay queued before the file expired is not retried")
	require.Len(t, adapter.files, 2)
}

type reportAdapter struct {
	err   error
	texts []string
	files [][]automation.Attachment
}

func (a *reportAdapter) Deliver(_ context.Context, _, _ map[string]any, _ []byte, message automation.Message, files []automation.Attachment) error {
	a.texts = append(a.texts, message.Text)
	a.files = append(a.files, files)
	return a.err
}

type silentBroadcaster struct{}

func (silentBroadcaster) BroadcastToUser(string, string, string, any) {}

// A document field subscriber is the user the document names, checked against
// the tenant's users.
func TestDocumentFieldSubscriberNotifiesTheDocumentUser(t *testing.T) {
	f := newReportFixture(t)
	author := f.reader(t, nil).userID
	path := "createdBy"
	rule, err := postgres.NewAutomationRuleRepo().Create(f.ctx, automations.CreateRuleRequest{RuleSettings: automations.RuleSettings{
		Name: "Tell the author", TriggerType: automations.TriggerEntityEvent, EventType: "posted",
		ReactionType: automations.ReactionNotify, ActionTemplate: "Posted {{ .doc.number }}", NotifSeverity: "info", MessageFormat: "text", IsActive: true,
		Subscribers: []automations.SubscriberInput{{SubscriberType: automations.SubDocField, DocFieldPath: &path, DeliveryMethod: "ui_notification"}},
	}})
	require.NoError(t, err)
	policies, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	worker := &MultiTenantWorker{factories: configuration.Compose(none.New(), registerProbe), broadcaster: silentBroadcaster{}}
	engine, err := worker.buildAutomationEngine(policies)
	require.NoError(t, err)
	handler := newOutboxHandler(engine, logger.Default(), nil)

	for _, createdBy := range []id.ID{author, id.New(), id.Nil()} {
		payload, err := json.Marshal(map[string]any{"entityType": "probe", "doc": map[string]any{"number": "INV-1", "createdBy": createdBy}})
		require.NoError(t, err)
		require.NoError(t, handler.Handle(f.ctx, &postgres.OutboxMessage{ID: id.New(), AggregateType: "probe", AggregateID: id.New(), EventType: "posted", CreatedAt: time.Now(), Payload: payload}))
	}

	var users []id.ID
	var messages []string
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT array_agg(user_id), array_agg(message) FROM sys_notifications`).Scan(&users, &messages))
	require.Equal(t, []id.ID{author}, users)
	require.Equal(t, []string{"Posted INV-1"}, messages)
	var statuses []string
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT array_agg(status ORDER BY id) FROM sys_automation_history WHERE rule_id=$1`, rule.ID).Scan(&statuses))
	require.Equal(t, []string{"success", "error", "skipped"}, statuses)

	// None of these entries went to a channel, so the API refuses to repeat them.
	histories := postgres.NewAutomationHistoryRepo()
	entries, _, err := histories.List(f.ctx, automations.HistoryFilter{RuleID: &rule.ID, Limit: 10})
	require.NoError(t, err)
	require.Len(t, entries, 3)
	api := gin.New()
	api.Use(middleware.ErrorHandler())
	handlers.NewAutomationHistoryHandler(handlers.NewBaseHandler(), histories, postgres.NewAutomationFileRepo()).RegisterRoutes(api.Group(""))
	for _, entry := range entries {
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, httptest.NewRequestWithContext(f.ctx, http.MethodPost, "/automation-history/"+entry.ID.String()+"/replay", http.NoBody))
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), "только отправку в канал")
	}
	var queued int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM sys_outbox WHERE aggregate_type='automation_history'`).Scan(&queued))
	require.Zero(t, queued)
}
