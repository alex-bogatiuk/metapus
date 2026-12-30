//go:build integration

package emulator

import (
	"context"
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/secretbox"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	repo "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/equipment_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

type fixtureClock struct{}

func (fixtureClock) Now() time.Time { return clock() }

// Exercise the E01 printer against real E02 storage. Pairing and delivery
// are simulated here until the service and transport are available.
func TestEquipmentPrinter(t *testing.T) {
	t.Setenv("EQUIPMENT_DISPATCH_ENABLED", "true")
	t.Setenv("AUTOMATION_ENCRYPTION_KEY", strings.Repeat("x", 32))
	cfg := none.New()
	db := testsupport.NewSecurityTenants(t, configuration.MigrationOptions(cfg)...)[0]
	ctx := db.Context(appctx.UserContext{IsAdmin: true})
	opts := options.NewService(configuration.Compose(cfg).DeclaredOptions(), postgres.NewOptionsRepo(), postgres.NewEventLogRepo())
	store := repo.New(opts, fixtureClock{})
	user, org, place, agent := id.New(), id.New(), id.New(), id.New()
	label, err := p.DecodeClaim(sample(t, "label-claim"), clock())
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO auth_users(id,email,password_hash) VALUES ($1,'operator@example.invalid','test')`, user)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO cat_organizations(id,code,name) VALUES ($1,'01','Org')`, org)
	require.NoError(t, err)
	_, err = opts.Set(ctx, e.OptionKey, true, &user)
	require.NoError(t, err)
	require.NoError(t, store.CreateWorkplace(ctx, e.Workplace{ID: place, OrganizationID: org, Code: "P", Name: "Printer"}))
	require.NoError(t, store.Assign(ctx, place, user))
	require.NoError(t, store.RegisterAgent(ctx, e.Agent{ID: agent, WorkplaceID: place, SecretDigest: [32]byte{1}}))
	_, err = db.Pool.Exec(ctx, `UPDATE sys_equipment_agents SET status='active' WHERE id=$1`, agent)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `UPDATE sys_equipment_workplaces SET binding_version=$1 WHERE id=$2`, label.BindingVersion, place)
	require.NoError(t, err)
	require.NoError(t, store.RegisterDevice(ctx, e.Device{ID: label.DeviceID, WorkplaceID: place, PhysicalKey: "EMU-01", Adapter: "emulator", Capabilities: []string{"label.print@1", "device.status@1"}, State: e.Active}))

	for _, tt := range []struct {
		name, sample string
		want         e.Status
		prints       int
	}{
		{"incomplete", "label-claim", e.Uncertain, 1},
		{"ready", "status-claim", e.Succeeded, 0},
		{"lost reply", "label-claim", e.Uncertain, 1},
		{"busy", "label-claim", e.Failed, 0},
		{"printed", "label-claim", e.Succeeded, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := printer{dir: t.TempDir(), serial: "EMU-01", lostReply: tt.name == "lost reply", busy: tt.name == "busy"}
			c, err := p.DecodeClaim(sample(t, tt.sample), clock())
			require.NoError(t, err)
			if tt.name != "incomplete" {
				c.JobID, c.AttemptID = id.New(), id.New()
			}
			start, _, err := p.Limits(c.Operation)
			require.NoError(t, err)
			j := e.Job{ID: c.JobID, InitiatorID: user, WorkplaceID: place, DeviceID: c.DeviceID, Owner: "test", BusinessKey: c.JobID.String(),
				Operation: c.Operation, SchemaVersion: c.SchemaVersion, BindingVersion: c.BindingVersion, SettingsVersion: 1,
				Effect: e.Effect(c.EffectClass), Fingerprint: c.Fingerprint, StartBefore: clock().Add(start)}
			require.NoError(t, db.Tx.RunInTransaction(ctx, func(tx context.Context) error {
				_, err := store.Enqueue(tx, j, c.Payload)
				return err
			}))
			change := e.Change{JobID: c.JobID, AttemptID: c.AttemptID, AgentID: agent, Generation: 1, LeaseDigest: sha256.Sum256([]byte(c.LeaseToken)), LeaseUntil: c.LeaseUntil, Action: e.Claim, Version: 1, CorrelationID: id.New()}
			require.NoError(t, store.Apply(ctx, change))
			change.Action, change.Version = e.Start, 2
			require.NoError(t, store.Apply(ctx, change))
			raw, err := json.Marshal(d.execute(t, c))
			require.NoError(t, err)
			if tt.name == "incomplete" {
				raw = sample(t, "incomplete")
			}
			r, err := p.DecodeResult(raw, c, p.Prior{PhysicalID: d.serial})
			require.NoError(t, err)
			change.Action = map[string]e.Action{p.Succeeded: e.Complete, p.Failed: e.Refused, p.Uncertain: e.MissingReply}[r.Outcome]
			change.Version = 3
			change.Result, err = json.Marshal(r)
			require.NoError(t, err)
			require.NoError(t, store.Apply(ctx, change))
			// A new server instance sees the same decision even if the
			// previous instance never acknowledged the result.
			restarted := repo.New(opts, fixtureClock{})
			require.Error(t, restarted.Apply(ctx, change))
			state, err := restarted.State(ctx, c.JobID)
			require.NoError(t, err)
			require.Equal(t, tt.want, state.Status)
			require.False(t, state.BlocksDevice())
			change.Action, change.Version = e.Start, state.Version
			if restarted.Apply(ctx, change) == nil {
				d.execute(t, c)
				t.Fatal("duplicate start authorized")
			}
			require.Equal(t, tt.prints, d.entries(t))
			var sealed []byte
			require.NoError(t, db.Pool.QueryRow(ctx, `SELECT result_sealed FROM sys_equipment_jobs WHERE id=$1`, c.JobID).Scan(&sealed))
			plain, err := secretbox.Open(sealed)
			require.NoError(t, err)
			require.JSONEq(t, string(change.Result), string(plain))
		})
	}
}
