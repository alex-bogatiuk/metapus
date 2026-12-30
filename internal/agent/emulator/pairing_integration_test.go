//go:build integration

package emulator

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/agentsession"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/authjwt"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/equipmentsignal"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	repo "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/equipment_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/security_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

type registry struct {
	tenant.Registry
	entries map[string]*tenant.Tenant
}

func (r registry) GetByID(_ context.Context, key string) (*tenant.Tenant, error) {
	if entry := r.entries[key]; entry != nil {
		return entry, nil
	}
	return nil, tenant.ErrTenantNotFound
}

type lab struct {
	operator                                 string
	signals                                  [2]*testSignals
	stop                                     [2]context.CancelFunc
	managers                                 [2]*tenantdb.Manager
	db                                       *testsupport.SecurityTenant
	servers                                  [2]*httptest.Server
	admin, reader, operatorUser, session, org, place id.ID
	tenant, foreign, adminToken, readerToken string
	logs                                     *observer.ObservedLogs
}

const (
	places     = "/equipment/workplaces"
	machine    = "/equipment-agent/"
	signingKey = "integration-only-secret-for-e03"
)

func (f *lab) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.db.Pool.Exec(t.Context(), sql, args...)
	require.NoError(t, err)
}

func newLab(t *testing.T) *lab { return buildLab(t, false) }
func buildLab(t *testing.T, delivery bool) *lab {
	t.Helper()
	t.Setenv("AUTOMATION_ENCRYPTION_KEY", strings.Repeat("x", 32))
	dbs := testsupport.NewSecurityTenants(t, configuration.MigrationOptions(none.New())...)
	f := &lab{db: dbs[0], tenant: dbs[0].ID.String(), foreign: dbs[1].ID.String(), admin: id.New(), session: id.New(), reader: id.New(), operatorUser: id.New(), org: id.New()}
	meta := testsupport.NewMetaDatabase(t)
	reg := registry{entries: map[string]*tenant.Tenant{}}
	for _, db := range dbs {
		_, err := meta.Exec(t.Context(), `INSERT INTO tenants(id,slug,display_name,db_name,configuration) VALUES ($1,$2,'test',$2,'none')`, db.ID, "test"+id.Compact(db.ID))
		require.NoError(t, err)
		conn := db.Pool.Config().ConnConfig
		reg.entries[db.ID.String()] = &tenant.Tenant{ID: db.ID.String(), DBHost: conn.Host, DBName: conn.Database, DBPort: int(conn.Port), Status: tenant.StatusActive}
		_, err = db.Pool.Exec(t.Context(), `INSERT INTO sys_functional_options(key,enabled) VALUES ('equipment',true)`)
		require.NoError(t, err)
	}
	f.exec(t, `INSERT INTO auth_users(id,email,password_hash) VALUES ($1,'admin@example.test','unused'),($2,'reader@example.test','unused')`, f.admin, f.reader)
	f.exec(t, `INSERT INTO cat_organizations(id,code,name) VALUES ($1,'01','Магазин № 1')`, f.org)
	profile := id.New()
	f.exec(t, `INSERT INTO auth_security_profiles(id,code,name,description) VALUES ($1,'shop','Магазин','')`, profile)
	f.exec(t, `INSERT INTO auth_security_profile_dimensions(profile_id,dimension_name,allowed_ids) VALUES ($1,'organization',$2)`, profile, []string{f.org.String()})
	f.exec(t, `INSERT INTO auth_user_security_profiles(user_id,profile_id) VALUES ($1,$2)`, f.reader, profile)
	grantRole := func(uid id.ID, code, name string, perms []string) {
		role := id.New()
		f.exec(t, `INSERT INTO auth_roles(id,code,name) VALUES($1,$2,$3)`, role, code, name)
		for _, permission := range perms {
			f.exec(t, `INSERT INTO auth_permissions(id,code,name,resource,action) VALUES($1,$2,$2,'equipment','read') ON CONFLICT(code) DO NOTHING`, id.New(), permission)
			f.exec(t, `INSERT INTO auth_role_permissions(role_id,permission_id) SELECT $1,id FROM auth_permissions WHERE code=$2`, role, permission)
		}
		f.exec(t, `INSERT INTO auth_user_roles(user_id,role_id) VALUES ($1,$2)`, uid, role)
	}
	grantRole(f.reader, "equipment_reader", "Наблюдатель", []string{"catalog:organization:read", auth.PermissionEquipmentRead})
	tokens := authjwt.NewJWTService(authjwt.DefaultJWTConfig(signingKey))
	sessions := auth_repo.NewSessionRepo()
	makeToken := func(uid, sid id.ID, admin bool) string {
		f.exec(t, `INSERT INTO auth_sessions(id,user_id,user_auth_version,policy_version,expires_at)
        SELECT $1,u.id,u.auth_version,p.version,now()+interval '1 hour' FROM auth_users u CROSS JOIN auth_policy_state p WHERE u.id=$2`, sid, uid)
		if admin {
			require.NoError(t, sessions.MarkSessionMFA(tenant.WithTxManager(t.Context(), f.db.Tx), sid, uid, time.Now(), "totp"))
		}
		state, err := sessions.GetSessionState(tenant.WithTxManager(t.Context(), f.db.Tx), uid, sid)
		require.NoError(t, err)
		token, _, err := tokens.GenerateAccessToken(uid.String(), f.tenant, sid.String(), "test@example.test", state.UserAuthVersion, state.PolicyVersion, nil, admin, nil)
		require.NoError(t, err)
		return "Bearer " + token
	}
	if delivery {
		t.Setenv("EQUIPMENT_DISPATCH_ENABLED", "true")
		f.exec(t, `INSERT INTO auth_users(id,email,password_hash) VALUES ($1,'operator@example.test','unused')`, f.operatorUser)
		f.exec(t, `INSERT INTO auth_user_security_profiles(user_id,profile_id) VALUES ($1,$2)`, f.operatorUser, profile)
		grantRole(f.operatorUser, "diagnostic", "Оператор", []string{"catalog:organization:read", auth.PermissionEquipmentRead, auth.PermissionEquipmentDiagnose})
		f.operator = makeToken(f.operatorUser, id.New(), false)
	}
	f.adminToken = makeToken(f.admin, f.session, true)
	f.readerToken = makeToken(f.reader, id.New(), false)
	core, logs := observer.New(zap.InfoLevel)
	f.logs = logs
	log := &logger.Logger{SugaredLogger: zap.New(core).Sugar()}
	conn := f.db.Pool.Config().ConnConfig
	for i := range f.servers {
		cfg := tenantdb.DefaultManagerConfig()
		cfg.DBUser, cfg.DBPassword, cfg.StatusCheckPeriod = conn.User, conn.Password, 0
		if delivery {
			cfg.PoolIdleTimeout = time.Second
		}
		manager := tenantdb.NewManager(cfg, reg, tenant.Schema{}, log)
		t.Cleanup(manager.Close)
		f.managers[i] = manager
		opts := []v1.RouterOption{v1.WithAgentSessions(agentsession.New(signingKey))}
		if delivery {
			ctx, stop := context.WithCancel(t.Context())
			relay := equipmentsignal.New(ctx, meta)
			done := make(chan struct{})
			go func() { defer close(done); relay.Run(ctx) }()
			t.Cleanup(func() { stop(); <-done })
			select {
			case <-relay.Ready():
			case <-time.After(5 * time.Second):
				t.Fatal("relay did not listen")
			}
			f.signals[i] = &testSignals{Relay: relay}
			f.stop[i] = stop
			opts = append(opts, v1.WithEquipmentSignals(f.signals[i]))
		}
		policies, err := security.NewPolicyEngine()
		require.NoError(t, err)
		t.Cleanup(policies.Stop)
		router := v1.NewRouter(v1.RouterConfig{Logger: log, MetaPool: meta, TenantManager: manager, Registry: configuration.Compose(none.New()), PolicyEngine: policies, Numerator: numerator.Noop(),
			ProfileProvider: security_profile.NewCachedProfileProvider(security_repo.NewProfileRepo(), time.Minute, 4),
			JWTValidator:    auth.NewAccessTokenValidator(tokens, sessions, auth_repo.NewUserRepo(), nil), MFARepo: auth_repo.NewMFARepo()}, opts...)
		var actual, want []string
		for _, r := range router.Routes() {
			if strings.HasPrefix(r.Path, "/api/v1/equipment") {
				actual = append(actual, r.Method+" "+r.Path)
			}
		}
		for _, r := range contracts.Routes() {
			if strings.HasPrefix(r.Path, "/equipment") {
				want = append(want, r.Method+" /api/v1"+r.Path)
			}
		}
		require.ElementsMatch(t, want, actual)
		f.servers[i] = httptest.NewTLSServer(router)
		t.Cleanup(f.servers[i].Close)
	}
	var saved dto.EquipmentWorkplace
	users := []id.ID{f.reader}
	if delivery {
		users = append(users, f.operatorUser)
	}
	f.call(t, 0, "POST", places, f.adminToken, dto.EquipmentWorkplaceRequest{OrganizationID: f.org, Code: "01", Name: "Касса № 1", UserIDs: users}, 201, &saved)
	f.place = saved.ID
	return f
}

type reply struct {
	code  int
	data  []byte
	err   error
	cache string
}

func (f *lab) request(i int, tenantID, method, path, authorization string, body any, keys ...string) reply {
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return reply{err: err}
		}
	}
	srv := f.servers[i]
	req, err := http.NewRequest(method, srv.URL+"/api/v1"+path, bytes.NewReader(data))
	if err != nil {
		return reply{err: err}
	}
	if len(keys) > 0 {
		req.Header.Set("Idempotency-Key", keys[0])
	}
	req.Header.Set("Authorization", authorization)
	req.Header.Set("X-Tenant-ID", tenantID)
	req.Header.Set("Content-Type", "application/json")
	res, err := srv.Client().Do(req)
	if err != nil {
		return reply{err: err}
	}
	defer func() { _ = res.Body.Close() }()
	data, err = io.ReadAll(res.Body)
	return reply{res.StatusCode, data, err, res.Header.Get("Cache-Control")}
}

func (f *lab) call(t *testing.T, i int, method, path, authorization string, body any, status int, out any) {
	t.Helper()
	r := f.request(i, f.tenant, method, path, authorization, body)
	require.NoError(t, r.err)
	if status != r.code && r.code >= 400 {
		t.Log(string(r.data))
	}
	require.Equal(t, status, r.code, "%s %s", method, path)
	if out != nil {
		require.NoError(t, json.UnmarshalStrict(r.data, out))
	}
	if status < 300 {
		require.Equal(t, "no-store", r.cache)
	}
}

func (f *lab) stepUp(t *testing.T, action string) {
	t.Helper()
	require.NoError(t, auth_repo.NewMFARepo().CreateStepUpConfirmation(tenant.WithTxManager(t.Context(), f.db.Tx), f.session, f.admin, f.tenant, action, time.Now().Add(time.Minute)))
}

func (f *lab) issue(t *testing.T) dto.EquipmentPairingCode {
	var code dto.EquipmentPairingCode
	f.call(t, 0, "POST", places+"/"+f.place.String()+"/pairings", f.adminToken, nil, 201, &code)
	return code
}

// The emulator's in-memory key store survives client re-creation.
type installationKey [32]byte

func newKey() installationKey            { var k installationKey; rand.Read(k[:]); return k }
func (k installationKey) secret() string { return base64.RawURLEncoding.EncodeToString(k[:]) }
func (k installationKey) digest() string {
	d := sha256.Sum256(k[:])
	return base64.RawURLEncoding.EncodeToString(d[:])
}
func (k installationKey) auth(uid id.ID) string {
	return "Installation " + uid.String() + "." + k.secret()
}

func TestEquipmentPairing(t *testing.T) {
	f := newLab(t)
	code := f.issue(t)
	key := newKey()
	pairAuth := "Pairing " + code.PairingID.String() + "." + code.Code
	body := dto.EquipmentPairRequest{SecretDigest: key.digest()}
	start := make(chan struct{})
	replies := make(chan reply, 2)
	for i := range 2 {
		go func() { <-start; replies <- f.request(i, f.tenant, "POST", machine+"pair", pairAuth, body) }()
	}
	close(start)
	a, b := <-replies, <-replies
	require.NoError(t, a.err)
	require.NoError(t, b.err)
	require.ElementsMatch(t, []int{201, 401}, []int{a.code, b.code})
	var count int
	require.NoError(t, f.db.Pool.QueryRow(t.Context(), "SELECT count(*) FROM sys_equipment_agents").Scan(&count))
	require.Equal(t, 1, count)

	// Both replies discarded. Only the key kept by the installer can recover it.
	var pending dto.EquipmentEnrollment
	f.call(t, 1, "POST", machine+"pairing-status", newKey().auth(code.PairingID), nil, 401, nil)
	f.call(t, 1, "POST", machine+"pairing-status", key.auth(code.PairingID), nil, 200, &pending)
	require.Equal(t, "pending", pending.Status)
	req := dto.EquipmentSessionRequest{ProtocolVersion: 1}
	f.call(t, 0, "POST", machine+"sessions", key.auth(pending.AgentID), req, 401, nil)
	var card dto.EquipmentWorkplace
	f.call(t, 0, "GET", places+"/"+f.place.String(), f.adminToken, nil, 200, &card)
	require.Equal(t, &pending, card.Pending)
	approve := "/equipment/pairings/" + code.PairingID.String() + "/approve"
	confirmation := dto.EquipmentApproval{AgentID: pending.AgentID}
	f.call(t, 1, "POST", approve, f.adminToken, confirmation, 403, nil)
	f.stepUp(t, "equipment.approve")
	f.call(t, 0, "POST", approve, f.adminToken, dto.EquipmentApproval{AgentID: id.New()}, 409, nil)
	f.call(t, 1, "POST", approve, f.adminToken, confirmation, 204, nil)
	f.call(t, 0, "POST", approve, f.adminToken, confirmation, 409, nil)
	f.call(t, 1, "POST", machine+"pairing-status", key.auth(code.PairingID), nil, 200, &pending)
	require.Equal(t, "approved", pending.Status)
	var session dto.EquipmentSession
	for i := range 2 {
		f.call(t, i, "POST", machine+"sessions", key.auth(pending.AgentID), req, 200, &session)
		require.Equal(t, f.place, session.WorkplaceID)
		require.Equal(t, int64(1), session.Generation)
		f.call(t, i, "POST", machine+"sessions", f.adminToken, req, 401, nil)
		f.call(t, i, "GET", places, "Bearer "+session.Token, nil, 401, nil)
		r := f.request(i, f.foreign, "POST", machine+"sessions", key.auth(pending.AgentID), req)
		require.NoError(t, r.err)
		require.Equal(t, 401, r.code)
	}
	// Discard all client state. A freshly started process has only its
	// installation record, with neither a pairing code nor a live token.
	f.restart(t, 1, pending.AgentID, key, 1)
	old := session.Token
	next := newKey()
	rotation := dto.EquipmentRotation{CurrentSecret: key.secret(), NextSecretDigest: next.digest()}
	f.call(t, 0, "POST", machine+"rotate", "Agent "+old, rotation, 204, nil)
	for i := range 2 {
		f.call(t, i, "POST", machine+"sessions", key.auth(pending.AgentID), req, 401, nil)
		f.call(t, i, "POST", machine+"sessions", next.auth(pending.AgentID), req, 200, &session)
		require.Equal(t, int64(2), session.Generation)
		f.call(t, i, "POST", machine+"rotate", "Agent "+old, dto.EquipmentRotation{CurrentSecret: next.secret(), NextSecretDigest: newKey().digest()}, 401, nil)
	}
	f.restart(t, 0, pending.AgentID, next, 2)
	revoke := "/equipment/agents/" + pending.AgentID.String() + "/revoke"
	f.call(t, 0, "POST", revoke, f.adminToken, nil, 403, nil)
	f.stepUp(t, "equipment.revoke")
	f.call(t, 1, "POST", revoke, f.adminToken, nil, 204, nil)
	for i := range 2 {
		f.call(t, i, "POST", machine+"sessions", next.auth(pending.AgentID), req, 401, nil)
		f.call(t, i, "POST", machine+"rotate", "Agent "+session.Token, dto.EquipmentRotation{CurrentSecret: next.secret(), NextSecretDigest: newKey().digest()}, 401, nil)
	}
	var audit string
	require.NoError(t, f.db.Pool.QueryRow(t.Context(), `SELECT string_agg(row_to_json(l)::text,',') FROM sys_event_log l`).Scan(&audit))
	require.Contains(t, audit, "equipment.revoked")
	logged, err := json.Marshal(f.logs.All())
	require.NoError(t, err)
	for _, secret := range []string{code.Code, key.secret(), next.secret(), old, session.Token} {
		require.NotContains(t, audit, secret)
		require.NotContains(t, string(logged), secret)
	}
}

func TestEquipmentAccess(t *testing.T) {
	f := newLab(t)
	var list []dto.EquipmentWorkplace
	card := places + "/" + f.place.String()
	f.call(t, 1, "GET", places, f.readerToken, nil, 200, &list)
	require.Len(t, list, 1)
	require.Nil(t, list[0].UserIDs)
	f.call(t, 0, "POST", card+"/pairings", f.readerToken, nil, 403, nil)
	otherOrg := id.New()
	f.exec(t, `INSERT INTO cat_organizations(id,code,name) VALUES ($1,'02','Магазин № 2')`, otherOrg)
	var other dto.EquipmentWorkplace
	f.call(t, 0, "POST", places, f.adminToken, dto.EquipmentWorkplaceRequest{OrganizationID: otherOrg, Code: "B", Name: "Другая касса", UserIDs: []id.ID{f.reader}}, 201, &other)
	f.call(t, 1, "GET", places, f.readerToken, nil, 200, &list)
	require.Len(t, list, 1)
	require.Equal(t, f.place, list[0].ID)
	f.call(t, 0, "GET", places+"/"+other.ID.String(), f.readerToken, nil, 404, nil)
	f.call(t, 1, "GET", card, f.readerToken, nil, 200, nil)
	enabled := true
	edit := dto.EquipmentWorkplaceUpdate{EquipmentWorkplaceRequest: dto.EquipmentWorkplaceRequest{OrganizationID: f.org, Code: "01", Name: "Касса № 1", UserIDs: []id.ID{}}, Enabled: &enabled, Version: 1}
	f.call(t, 0, "PUT", card, f.readerToken, edit, 403, nil)
	var saved dto.EquipmentWorkplace
	f.call(t, 0, "PUT", card, f.adminToken, edit, 200, &saved)
	require.Equal(t, int64(2), saved.Version)
	f.call(t, 1, "PUT", card, f.adminToken, edit, 409, nil)
	f.call(t, 1, "GET", card, f.readerToken, nil, 404, nil)
	f.call(t, 1, "GET", places, f.readerToken, nil, 200, &list)
	require.Empty(t, list)
	edit.Version = 2
	edit.UserIDs = []id.ID{f.reader, f.reader}
	f.call(t, 0, "PUT", card, f.adminToken, edit, 400, nil)
	f.call(t, 1, "GET", card, f.adminToken, nil, 200, &saved)
	require.Equal(t, int64(2), saved.Version)
}

func TestEquipmentExpiry(t *testing.T) {
	f := newLab(t)
	key := newKey()
	body := dto.EquipmentPairRequest{SecretDigest: key.digest()}
	code := f.issue(t)
	pairAuth := "Pairing " + code.PairingID.String() + "." + code.Code
	f.exec(t, `UPDATE sys_equipment_pairings SET expires_at=now() WHERE id=$1`, code.PairingID)
	for i := range 2 {
		f.call(t, i, "POST", machine+"pair", pairAuth, body, 401, nil)
	}
	code = f.issue(t)
	pairAuth = "Pairing " + code.PairingID.String() + "." + code.Code
	for i := range 5 {
		f.call(t, i%2, "POST", machine+"pair", "Pairing "+code.PairingID.String()+"."+newKey().secret(), body, 401, nil)
	}
	f.call(t, 1, "POST", machine+"pair", pairAuth, body, 401, nil)
	var tries int
	require.NoError(t, f.db.Pool.QueryRow(t.Context(), "SELECT tries FROM sys_equipment_pairings WHERE id=$1", code.PairingID).Scan(&tries))
	require.Equal(t, 5, tries)
	code = f.issue(t)
	var pending dto.EquipmentEnrollment
	f.call(t, 0, "POST", machine+"pair", "Pairing "+code.PairingID.String()+"."+code.Code, body, 201, &pending)
	f.exec(t, `UPDATE sys_equipment_pairings SET expires_at=now() WHERE id=$1`, code.PairingID)
	f.stepUp(t, "equipment.approve")
	f.call(t, 1, "POST", "/equipment/pairings/"+code.PairingID.String()+"/approve", f.adminToken, dto.EquipmentApproval{AgentID: pending.AgentID}, 409, nil)
	f.call(t, 0, "POST", machine+"pairing-status", key.auth(code.PairingID), nil, 401, nil)
	f.call(t, 1, "POST", machine+"sessions", key.auth(pending.AgentID), dto.EquipmentSessionRequest{ProtocolVersion: 1}, 401, nil)
}

func TestEquipmentRateLimitBeforeTenantLookup(t *testing.T) {
	f := newLab(t)
	// Even requests rejected before tenant binding consume the IP budget.
	var limited bool
	for range 14 {
		resp := f.request(0, "", "POST", machine+"pair", f.adminToken, nil)
		require.NoError(t, resp.err)
		if resp.code == 429 {
			limited = true
			break
		}
		require.Equal(t, 401, resp.code)
	}
	require.True(t, limited)
}

func TestEquipmentRevocationDuringPrint(t *testing.T) {
	f := newLab(t)
	t.Setenv("EQUIPMENT_DISPATCH_ENABLED", "true")
	code := f.issue(t)
	key := newKey()
	var pending dto.EquipmentEnrollment
	f.call(t, 1, "POST", machine+"pair", "Pairing "+code.PairingID.String()+"."+code.Code, dto.EquipmentPairRequest{SecretDigest: key.digest()}, 201, &pending)
	f.stepUp(t, "equipment.approve")
	f.call(t, 0, "POST", "/equipment/pairings/"+code.PairingID.String()+"/approve", f.adminToken, dto.EquipmentApproval{AgentID: pending.AgentID}, 204, nil)
	var session dto.EquipmentSession
	f.call(t, 1, "POST", machine+"sessions", key.auth(pending.AgentID), dto.EquipmentSessionRequest{ProtocolVersion: 1}, 200, &session)
	opts := options.NewService(configuration.Compose(none.New()).DeclaredOptions(), postgres.NewOptionsRepo(), postgres.NewEventLogRepo())
	store := repo.New(opts, fixtureClock{})
	ctx := tenant.WithTxManager(t.Context(), f.db.Tx)
	d := printer{dir: t.TempDir(), serial: "PRIVATE-SERIAL"}
	device := id.New()
	require.NoError(t, store.RegisterDevice(ctx, e.Device{ID: device, WorkplaceID: f.place, PhysicalKey: d.serial, Adapter: "emulator", Capabilities: []string{"label.print@1", "device.status@1"}, State: e.Active}))

	// E05 delivery is simulated at the repository boundary.
	run := func(name string) e.Change {
		c, err := p.DecodeClaim(sample(t, name+"-claim"), clock())
		require.NoError(t, err)
		c.DeviceID, c.BindingVersion = device, 1
		c.Fingerprint, err = c.ComputeFingerprint()
		require.NoError(t, err)
		j := e.Job{ID: c.JobID, InitiatorID: f.reader, WorkplaceID: f.place, DeviceID: device, BindingVersion: 1, SettingsVersion: 1,
			Owner: "platform", BusinessKey: c.JobID.String(), Operation: c.Operation, SchemaVersion: 1, Effect: e.Effect(c.EffectClass), Fingerprint: c.Fingerprint, StartBefore: clock().Add(time.Minute)}
		require.NoError(t, f.db.Tx.RunInTransaction(ctx, func(tx context.Context) error {
			_, err := store.Enqueue(tx, j, c.Payload)
			return err
		}))
		change := e.Change{Action: e.Claim, Version: 1, JobID: c.JobID, AttemptID: c.AttemptID, AgentID: pending.AgentID, Generation: session.Generation,
			LeaseDigest: sha256.Sum256([]byte(c.LeaseToken)), LeaseUntil: c.LeaseUntil, CorrelationID: id.New()}
		require.NoError(t, store.Apply(ctx, change))
		change.Action, change.Version = e.Start, 2
		require.NoError(t, store.Apply(ctx, change))
		change.Action, change.Version = e.Complete, 3
		change.Result, err = json.Marshal(d.execute(t, c))
		require.NoError(t, err)
		return change
	}
	status := run("status")
	require.NoError(t, store.Apply(ctx, status))
	card := "/equipment/jobs/" + status.JobID.String()
	list := "/equipment/jobs?workplaceId=" + f.place.String()
	for i := range 2 {
		var read dto.EquipmentJob
		f.call(t, i, "GET", card, f.readerToken, nil, 200, &read)
		require.Equal(t, "ready", read.DeviceState)
		require.Equal(t, p.StatusRead, read.ResultCode)
		var jobs dto.EquipmentJobList
		f.call(t, i, "GET", list, f.readerToken, nil, 200, &jobs)
		require.Len(t, jobs.Items, 1)
		require.Empty(t, jobs.Items[0].DeviceState)
	}
	printing := run("label")
	require.Equal(t, 1, d.entries(t))
	f.call(t, 0, "POST", machine+"rotate", "Agent "+session.Token, dto.EquipmentRotation{CurrentSecret: key.secret(), NextSecretDigest: newKey().digest()}, 409, nil)
	f.stepUp(t, "equipment.revoke")
	f.call(t, 1, "POST", "/equipment/agents/"+pending.AgentID.String()+"/revoke", f.adminToken, nil, 204, nil)
	require.Error(t, store.Apply(ctx, printing))
	state, err := store.State(ctx, printing.JobID)
	require.NoError(t, err)
	require.Equal(t, e.Uncertain, state.Status)
	f.call(t, 0, "POST", places+"/"+f.place.String()+"/pairings", f.adminToken, nil, 409, nil)
	var current dto.EquipmentWorkplace
	f.call(t, 1, "GET", places+"/"+f.place.String(), f.adminToken, nil, 200, &current)
	require.Equal(t, int64(2), current.Version)
	enabled := true
	edit := dto.EquipmentWorkplaceUpdate{EquipmentWorkplaceRequest: dto.EquipmentWorkplaceRequest{OrganizationID: f.org, Code: "01", Name: "Касса № 1", UserIDs: []id.ID{}}, Enabled: &enabled, Version: current.Version}
	f.call(t, 0, "PUT", places+"/"+f.place.String(), f.adminToken, edit, 200, nil)
	for i := range 2 {
		f.call(t, i, "GET", card, f.readerToken, nil, 404, nil)
		f.call(t, i, "GET", list, f.readerToken, nil, 404, nil)
	}
}

func TestEquipmentUsersEndpointAndHistoryPagination(t *testing.T) {
	f := newLab(t)
	t.Setenv("EQUIPMENT_DISPATCH_ENABLED", "true")

	// Create a non-admin manager with equipment:read + equipment:manage + catalog:organization:read (no system:admin!)
	managerID := id.New()
	inactiveID := id.New()
	f.exec(t, `INSERT INTO auth_users(id,email,first_name,last_name,password_hash,is_active) VALUES
		($1,'eq-manager@example.test','Иван','Петров','unused',true),
		($2,'inactive@example.test','Архивный','Оператор','unused',false)`, managerID, inactiveID)
	mgrRole := id.New()
	f.exec(t, `INSERT INTO auth_roles(id,code,name) VALUES($1,'eq_mgr','Управляющий оборудованием')`, mgrRole)
	for _, perm := range []string{"catalog:organization:read", auth.PermissionEquipmentRead, auth.PermissionEquipmentManage} {
		f.exec(t, `INSERT INTO auth_permissions(id,code,name,resource,action) VALUES($1,$2,$2,'equipment','manage') ON CONFLICT(code) DO NOTHING`, id.New(), perm)
		f.exec(t, `INSERT INTO auth_role_permissions(role_id,permission_id) SELECT $1,id FROM auth_permissions WHERE code=$2`, mgrRole, perm)
	}
	f.exec(t, `INSERT INTO auth_user_roles(user_id,role_id) VALUES ($1,$2)`, managerID, mgrRole)
	tokens := authjwt.NewJWTService(authjwt.DefaultJWTConfig(signingKey))
	sessions := auth_repo.NewSessionRepo()
	mgrSession := id.New()
	f.exec(t, `INSERT INTO auth_sessions(id,user_id,user_auth_version,policy_version,expires_at)
		SELECT $1,u.id,u.auth_version,p.version,now()+interval '1 hour' FROM auth_users u CROSS JOIN auth_policy_state p WHERE u.id=$2`, mgrSession, managerID)
	state, err := sessions.GetSessionState(tenant.WithTxManager(t.Context(), f.db.Tx), managerID, mgrSession)
	require.NoError(t, err)
	rawToken, _, err := tokens.GenerateAccessToken(managerID.String(), f.tenant, mgrSession.String(), "eq-manager@example.test", state.UserAuthVersion, state.PolicyVersion, nil, false, nil)
	require.NoError(t, err)
	managerToken := "Bearer " + rawToken

	// Reader without equipment:manage gets 403
	f.call(t, 0, "GET", "/equipment/users", f.readerToken, nil, 403, nil)

	// Non-admin manager gets active users only by default
	var users []dto.EquipmentUser
	f.call(t, 0, "GET", "/equipment/users", managerToken, nil, 200, &users)
	idsFound := make(map[id.ID]dto.EquipmentUser, len(users))
	for _, u := range users {
		idsFound[u.ID] = u
	}
	require.Contains(t, idsFound, managerID)
	require.Contains(t, idsFound, f.reader)
	require.NotContains(t, idsFound, inactiveID)
	require.Equal(t, "Иван Петров", idsFound[managerID].DisplayName)
	require.True(t, idsFound[managerID].Active)

	// Search + explicit ids preserves already-assigned users (including inactive ones with Active=false)
	var filtered []dto.EquipmentUser
	f.call(t, 1, "GET", "/equipment/users?search=Петров&ids="+f.reader.String()+","+inactiveID.String(), managerToken, nil, 200, &filtered)
	filteredMap := make(map[id.ID]dto.EquipmentUser, len(filtered))
	for _, u := range filtered {
		filteredMap[u.ID] = u
	}
	require.Contains(t, filteredMap, managerID)
	require.Contains(t, filteredMap, f.reader)
	require.Contains(t, filteredMap, inactiveID)
	require.False(t, filteredMap[inactiveID].Active)

	// Verify descending order and cursor pagination on GET /equipment/jobs?workplaceId=... with 55 jobs
	opts := options.NewService(configuration.Compose(none.New()).DeclaredOptions(), postgres.NewOptionsRepo(), postgres.NewEventLogRepo())
	store := repo.New(opts, fixtureClock{})
	ctx := tenant.WithTxManager(t.Context(), f.db.Tx)
	device := id.New()
	require.NoError(t, store.RegisterDevice(ctx, e.Device{ID: device, WorkplaceID: f.place, PhysicalKey: strings.Repeat("c", 64), Adapter: p.EmulatedPrinter + "@1", Capabilities: []string{"device.status@1"}, State: e.Active}))

	createdIDs := make([]id.ID, 0, 55)
	for range 55 {
		jid := id.New()
		createdIDs = append(createdIDs, jid)
		j := e.Job{
			ID: jid, InitiatorID: f.reader, WorkplaceID: f.place, DeviceID: device,
			BindingVersion: 1, SettingsVersion: 1, Owner: "platform",
			BusinessKey: "page-" + jid.String(), Operation: p.DeviceStatus, SchemaVersion: 1,
			Effect: e.Read, Fingerprint: strings.Repeat("a", 64), StartBefore: clock().Add(time.Minute),
		}
		require.NoError(t, f.db.Tx.RunInTransaction(ctx, func(tx context.Context) error {
			_, err := store.Enqueue(tx, j, []byte("{}"))
			return err
		}))
	}

	var page1 dto.EquipmentJobList
	f.call(t, 0, "GET", "/equipment/jobs?workplaceId="+f.place.String(), f.readerToken, nil, 200, &page1)
	require.Len(t, page1.Items, 50)
	require.NotNil(t, page1.NextCursor)
	// Newest first (descending UUIDv7 order)
	require.Equal(t, createdIDs[54], page1.Items[0].ID)
	require.Equal(t, createdIDs[5], page1.Items[49].ID)
	require.Equal(t, createdIDs[5], *page1.NextCursor)

	var page2 dto.EquipmentJobList
	f.call(t, 1, "GET", "/equipment/jobs?workplaceId="+f.place.String()+"&after="+page1.NextCursor.String(), f.readerToken, nil, 200, &page2)
	require.Len(t, page2.Items, 5)
	require.Nil(t, page2.NextCursor)
	require.Equal(t, createdIDs[4], page2.Items[0].ID)
	require.Equal(t, createdIDs[0], page2.Items[4].ID)
}

// A private pipe stands in for OS credential storage in the emulator.
// The child has no database credentials and no access to the parent router.
type savedBinding struct {
	URL, Tenant  string
	Agent, Place id.ID
	Certificate  []byte
	Key          installationKey
	Generation   int64
}

func (f *lab) restart(t *testing.T, replica int, agent id.ID, k installationKey, generation int64) {
	t.Helper()
	srv := f.servers[replica]
	binding, err := json.Marshal(savedBinding{URL: srv.URL, Tenant: f.tenant, Agent: agent, Place: f.place, Certificate: srv.Certificate().Raw, Key: k, Generation: generation})
	require.NoError(t, err)
	exe, err := os.Executable()
	require.NoError(t, err)
	child := exec.CommandContext(t.Context(), exe, "-test.run=^TestAgentResumeProcess$")
	child.Env = []string{"METAPUS_EMULATOR_RESUME=1"}
	child.Stdin = bytes.NewReader(binding)
	output, err := child.CombinedOutput()
	require.NoError(t, err, string(output))
}

func TestAgentResumeProcess(t *testing.T) {
	if os.Getenv("METAPUS_EMULATOR_RESUME") != "1" {
		return
	}
	data, err := io.ReadAll(os.Stdin)
	require.NoError(t, err)
	var b savedBinding
	require.NoError(t, json.UnmarshalStrict(data, &b))
	cert, err := x509.ParseCertificate(b.Certificate)
	require.NoError(t, err)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	client := http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	request, err := http.NewRequestWithContext(t.Context(), "POST", b.URL+"/api/v1/equipment-agent/sessions", strings.NewReader(`{"protocolVersion":1}`))
	require.NoError(t, err)
	request.Header.Set("Authorization", b.Key.auth(b.Agent))
	request.Header.Set("X-Tenant-ID", b.Tenant)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	require.Equal(t, 200, response.StatusCode)
	data, err = io.ReadAll(response.Body)
	require.NoError(t, err)
	var session dto.EquipmentSession
	require.NoError(t, json.UnmarshalStrict(data, &session))
	require.Equal(t, b.Generation, session.Generation)
	require.Equal(t, b.Place, session.WorkplaceID)
	require.NotEmpty(t, session.Token)
}
