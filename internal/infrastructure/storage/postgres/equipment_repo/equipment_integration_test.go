//go:build integration

package equipment_repo_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/secretbox"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	repo "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/equipment_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

type fixture struct {
	*repo.Store
	db                                  *testsupport.SecurityTenant
	ctx                                 context.Context
	org, user, workplace, agent, device id.ID
	clock                               *clock
	opts                                *options.Service
}

func setup(t *testing.T) *fixture {
	t.Helper()
	t.Setenv("EQUIPMENT_DISPATCH_ENABLED", "true")
	t.Setenv("AUTOMATION_ENCRYPTION_KEY", strings.Repeat("x", 32))
	dbs := testsupport.NewSecurityTenants(t, configuration.MigrationOptions(none.New())...)
	reg := configuration.Compose(none.New())
	opts := options.NewService(reg.DeclaredOptions(), postgres.NewOptionsRepo(), postgres.NewEventLogRepo())
	c := &clock{now: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}
	f := &fixture{Store: repo.New(opts, c), db: dbs[0], org: id.New(), user: id.New(), workplace: id.New(), agent: id.New(), device: id.New(), clock: c, opts: opts}
	f.ctx = f.db.Context(appctx.UserContext{IsAdmin: true})
	ctx := f.ctx
	_, err := f.db.Pool.Exec(ctx, `INSERT INTO cat_organizations(id,code,name) VALUES($1,'01','Org')`, f.org)
	require.NoError(t, err)
	_, err = f.db.Pool.Exec(ctx, `INSERT INTO auth_users(id,email,password_hash) VALUES($1,'test@example.invalid','test')`, f.user)
	require.NoError(t, err)
	require.NoError(t, f.CreateWorkplace(ctx, e.Workplace{ID: f.workplace, OrganizationID: f.org, Code: "A", Name: "First"}))
	require.NoError(t, f.Assign(ctx, f.workplace, f.user))
	require.NoError(t, f.RegisterAgent(ctx, e.Agent{ID: f.agent, WorkplaceID: f.workplace, SecretDigest: [32]byte{1}}))
	f.exec(t, `UPDATE sys_equipment_agents SET status='active' WHERE id=$1`, f.agent)
	require.NoError(t, f.RegisterDevice(ctx, e.Device{ID: f.device, WorkplaceID: f.workplace, PhysicalKey: "EMU-01", Adapter: "emulator", Capabilities: []string{"label.print@1", "device.status@1", "test.effect@1"}, State: e.Active}))
	enabled, err := opts.Enabled(dbs[1].Context(appctx.UserContext{IsAdmin: true}), e.OptionKey)
	require.NoError(t, err)
	require.False(t, enabled)
	_, err = opts.Set(ctx, e.OptionKey, true, &f.user)
	require.NoError(t, err)
	return f
}

func (f *fixture) exec(t *testing.T, sql string, uid id.ID) {
	t.Helper()
	_, err := f.db.Pool.Exec(f.ctx, sql, uid)
	require.NoError(t, err)
}

func (f *fixture) job(effect e.Effect) e.Job {
	j := e.Job{ID: id.New(), InitiatorID: f.user, WorkplaceID: f.workplace, DeviceID: f.device,
		BindingVersion: 1, SettingsVersion: 1, SchemaVersion: 1, Operation: p.LabelPrint, Owner: "test",
		BusinessKey: id.New().String(), Effect: effect, Fingerprint: strings.Repeat("a", 64), StartBefore: f.clock.Now().Add(time.Minute)}
	if effect == e.Read {
		j.Operation = p.DeviceStatus
	}
	if effect == e.Irreversible {
		j.Operation = "test.effect"
	}
	return j
}

func (f *fixture) enqueue(j e.Job) error {
	return f.db.Tx.RunInTransaction(f.ctx, func(ctx context.Context) error {
		_, err := f.Enqueue(ctx, j, []byte("sensitive command"))
		return err
	})
}

func (f *fixture) claim(job id.ID) e.Change {
	return e.Change{JobID: job, Version: 1, AttemptID: id.New(), AgentID: f.agent, Generation: 1, Action: e.Claim,
		LeaseDigest: [32]byte{2}, LeaseUntil: f.clock.Now().Add(30 * time.Second), CorrelationID: id.New()}
}

func TestEquipmentConstraints(t *testing.T) {
	f := setup(t)
	ctx := f.ctx
	other := id.New()
	require.NoError(t, f.CreateWorkplace(ctx, e.Workplace{ID: other, OrganizationID: f.org, Code: "B", Name: "Second"}))
	second := id.New()
	require.NoError(t, f.RegisterAgent(ctx, e.Agent{ID: second, WorkplaceID: f.workplace, SecretDigest: [32]byte{2}}))
	_, err := f.db.Pool.Exec(ctx, `UPDATE sys_equipment_agents SET status='active' WHERE id=$1`, second)
	require.ErrorContains(t, err, "23505")
	require.Error(t, f.RegisterDevice(ctx, e.Device{ID: id.New(), WorkplaceID: other, PhysicalKey: "EMU-01", Adapter: "other", Capabilities: []string{"status"}, State: e.Active}))
	require.Error(t, f.Assign(ctx, f.workplace, f.user))
	pairing := e.Pairing{ID: id.New(), WorkplaceID: other, InitiatorID: f.user, CodeDigest: [32]byte{1}, ExpiresAt: f.clock.Now().Add(time.Minute)}
	require.NoError(t, f.IssuePairing(ctx, pairing))
	_, err = f.db.Pool.Exec(ctx, `UPDATE sys_equipment_pairings SET equipment_agent_id=$1,status='pending' WHERE id=$2`, f.agent, pairing.ID)
	require.ErrorContains(t, err, "23503")
	job := f.job(e.Read)
	require.NoError(t, f.enqueue(job))
	_, err = f.db.Pool.Exec(ctx, `UPDATE sys_equipment_jobs SET equipment_workplace_id=$1 WHERE id=$2`, other, job.ID)
	require.ErrorContains(t, err, "23503")
	f.exec(t, `UPDATE cat_organizations SET deletion_mark=true WHERE id=$1`, f.org)
	reg := v1.BuildReadRegistry(configuration.Compose(none.New()))
	ctx = readaccess.WithService(ctx, postgres.NewAuthorizedReadService(reg, nil))
	deleter := postgres.NewMarkedObjectsRepo(reg, nil)
	plan, err := deleter.PlanDeletion(ctx, []domain.MarkedObjectRef{{EntityName: "Organization", EntityID: f.org}})
	require.NoError(t, err)
	require.Equal(t, 1, plan.Blocked)
	require.Error(t, f.enqueue(f.job(e.Read)))
}

func TestEquipmentHistoryAndOptions(t *testing.T) {
	f := setup(t)
	ctx := f.ctx
	j := f.job(e.Repeatable)
	_, err := f.Enqueue(ctx, j, []byte("missing tx"))
	require.Error(t, err)
	rollback := errors.New("rollback")
	err = f.db.Tx.RunInTransaction(ctx, func(tx context.Context) error {
		_, err := f.Enqueue(tx, j, []byte("test"))
		require.NoError(t, err)
		var count int
		require.NoError(t, f.db.Tx.GetQuerier(tx).QueryRow(tx, `SELECT count(*) FROM sys_equipment_events`).Scan(&count))
		require.Equal(t, 1, count)
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	var count int
	require.NoError(t, f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM sys_equipment_events`).Scan(&count))
	require.Zero(t, count)
	require.NoError(t, f.enqueue(j))
	replay := j
	replay.ID = id.New()
	require.NoError(t, f.enqueue(replay))
	replay.Fingerprint = strings.Repeat("b", 64)
	require.Error(t, f.enqueue(replay))
	c := f.claim(j.ID)
	err = f.db.Tx.RunInTransaction(ctx, func(tx context.Context) error {
		require.NoError(t, f.Apply(tx, c))
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	state, err := f.State(ctx, j.ID)
	require.NoError(t, err)
	require.Equal(t, e.Queued, state.Status)
	require.Zero(t, state.Attempts)
	require.NoError(t, f.Apply(ctx, c))
	c.Action = e.Start
	c.Version++
	bad := c
	bad.LeaseDigest[0]++
	require.Error(t, f.Apply(ctx, bad))
	t.Setenv("EQUIPMENT_DISPATCH_ENABLED", "false")
	require.Error(t, f.Apply(ctx, c))
	t.Setenv("EQUIPMENT_DISPATCH_ENABLED", "true")
	require.NoError(t, f.Apply(ctx, c))
	require.Error(t, f.Apply(ctx, c))
	_, err = f.opts.Set(ctx, e.OptionKey, false, &f.user)
	require.NoError(t, err)
	require.Error(t, f.enqueue(f.job(e.Read)))
	c.Action, c.Result, c.Version = e.Complete, []byte("sensitive result"), 3
	require.NoError(t, f.Apply(ctx, c))
	var payload, result []byte
	require.NoError(t, f.db.Pool.QueryRow(ctx, `SELECT payload_sealed,result_sealed FROM sys_equipment_jobs WHERE id=$1`, j.ID).Scan(&payload, &result))
	for raw, want := range map[string]string{string(payload): "sensitive command", string(result): "sensitive result"} {
		require.NotContains(t, raw, want)
		plain, err := secretbox.Open([]byte(raw))
		require.NoError(t, err)
		require.Equal(t, want, string(plain))
	}
	var history []string
	require.NoError(t, f.db.Pool.QueryRow(ctx, `SELECT array_agg(status ORDER BY version) FROM sys_equipment_events`).Scan(&history))
	require.Equal(t, []string{"queued", "claimed", "running", "succeeded"}, history)
	for _, sql := range []string{`DELETE FROM sys_equipment_events`, `UPDATE sys_equipment_events SET reason='x'`, `DELETE FROM sys_equipment_jobs`, `DELETE FROM sys_equipment_attempts`, `DELETE FROM sys_equipment_devices`} {
		_, err = f.db.Pool.Exec(ctx, sql)
		require.Error(t, err, sql)
	}
	t.Setenv("AUTOMATION_ENCRYPTION_KEY", "")
	_, err = f.opts.Set(ctx, e.OptionKey, true, &f.user)
	require.Error(t, err)
	enabled, err := f.opts.Enabled(ctx, e.OptionKey)
	require.NoError(t, err)
	require.False(t, enabled)
}

func TestEquipmentContacts(t *testing.T) {
	pool := testsupport.NewMetaDatabase(t)
	ctx := t.Context()
	store := repo.Contacts{Meta: pool}
	agent, first, second := id.New(), id.New(), id.New()
	for _, uid := range []id.ID{first, second} {
		_, err := pool.Exec(ctx, `INSERT INTO tenants(id,slug,display_name,db_name,configuration) VALUES ($1,$2,'test',$2,'none')`, uid, "tenant"+id.Compact(uid))
		require.NoError(t, err)
	}
	contact := e.Contact{TenantID: first, AgentID: agent, LastSeen: time.Now().UTC().Truncate(time.Microsecond), Version: "2"}
	require.NoError(t, store.Observe(ctx, contact))
	older := contact
	older.LastSeen = older.LastSeen.Add(-time.Hour)
	older.Version = "1"
	require.NoError(t, store.Observe(ctx, older))
	got, err := store.LastContact(ctx, first, agent)
	require.NoError(t, err)
	require.Equal(t, "2", got.Version)
	require.True(t, got.LastSeen.Equal(contact.LastSeen))
	got, err = store.LastContact(ctx, second, agent)
	require.NoError(t, err)
	require.True(t, got.LastSeen.IsZero())
}

func TestEquipmentLeaseAndRecovery(t *testing.T) {
	f := setup(t)
	ctx := f.ctx
	for _, effect := range []e.Effect{e.Read, e.Repeatable, e.Irreversible} {
		t.Run(string(effect), func(t *testing.T) {
			first, second := f.job(effect), f.job(e.Read)
			require.NoError(t, f.enqueue(first))
			require.NoError(t, f.enqueue(second))
			c := f.claim(first.ID)
			other := f.claim(second.ID)
			require.NoError(t, f.Apply(ctx, c))
			require.Error(t, f.Apply(ctx, other))
			c.Version++
			c.Action = e.Start
			if effect == e.Irreversible {
				require.Error(t, f.Apply(ctx, c))
				c.Snapshot = []byte("before")
			}
			require.NoError(t, f.Apply(ctx, c))
			c.Version++
			c.Action = e.LeaseExpired
			c.AgentID = id.Nil()
			require.Error(t, f.Apply(ctx, c))
			f.clock.now = f.clock.now.Add(30 * time.Second)
			late := c
			late.Action, late.AgentID, late.Result = e.Complete, f.agent, []byte("late")
			require.Error(t, f.Apply(ctx, late))
			require.NoError(t, f.Apply(ctx, c))
			got, err := f.State(ctx, first.ID)
			require.NoError(t, err)
			require.Equal(t, effect == e.Irreversible, got.BlocksDevice())
			if effect == e.Read {
				require.Equal(t, e.Queued, got.Status)
			} else {
				require.Equal(t, e.Uncertain, got.Status)
			}
			other.LeaseUntil = f.clock.now.Add(time.Minute)
			if effect == e.Irreversible {
				require.Error(t, f.Apply(ctx, other))
				c.Action, c.Version, c.UserID, c.Result = e.Confirmed, 4, f.user, []byte("found")
				require.Error(t, f.Apply(ctx, c))
				c.EvidenceID = id.New()
				require.NoError(t, f.Apply(ctx, c))
			}
			require.NoError(t, f.Apply(ctx, other))
			other.Action, other.Version, other.UserID, other.AgentID = e.Cancel, 2, f.user, id.Nil()
			require.NoError(t, f.Apply(ctx, other))
		})
	}
}

func TestEquipmentConcurrentClaim(t *testing.T) {
	f := setup(t)
	j := f.job(e.Read)
	require.NoError(t, f.enqueue(j))
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			select {
			case <-start:
			case <-t.Context().Done():
				results <- t.Context().Err()
				return
			}
			results <- f.Apply(f.ctx, f.claim(j.ID))
		}()
	}
	close(start)
	a, b := <-results, <-results
	require.NotEqual(t, a == nil, b == nil)
	var count int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM sys_equipment_attempts`).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM sys_equipment_events`).Scan(&count))
	require.Equal(t, 2, count)
}

func TestEquipmentVerifiedNoCall(t *testing.T) {
	f := setup(t)
	ctx := f.ctx
	j := f.job(e.Repeatable)
	require.NoError(t, f.enqueue(j))
	c := f.claim(j.ID)
	require.NoError(t, f.Apply(ctx, c))
	c.Action, c.Version = e.Start, 2
	require.NoError(t, f.Apply(ctx, c))
	c.Action, c.Version, c.Result = e.MissingReply, 3, []byte("lost reply")
	require.NoError(t, f.Apply(ctx, c))

	// Only the server can decide to requeue after checking the journal.
	c.Action, c.Version, c.EvidenceID = e.VerifiedNoCall, 4, id.New()
	require.Error(t, f.Apply(ctx, c))
	c.AgentID = id.Nil()
	require.NoError(t, f.Apply(ctx, c))
	var cleared bool
	require.NoError(t, f.db.Pool.QueryRow(ctx, `SELECT result_sealed IS NULL FROM sys_equipment_jobs WHERE id=$1`, j.ID).Scan(&cleared))
	require.True(t, cleared)
	next := f.claim(j.ID)
	next.Version = 5
	require.NoError(t, f.Apply(ctx, next))
	c.Action, c.AgentID, c.Version = e.Start, f.agent, 6
	require.Error(t, f.Apply(ctx, c))
	next.Action, next.Version = e.Start, 6
	require.NoError(t, f.Apply(ctx, next))
	state, err := f.State(ctx, j.ID)
	require.NoError(t, err)
	require.Equal(t, 2, state.Attempts)
	require.Equal(t, e.Running, state.Status)
}
