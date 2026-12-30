//go:build integration

package emulator

import (
	"context"
	"crypto/x509"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/agent"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

type testVault map[string]string

func (v testVault) Load(account string) (string, error) {
	if record, ok := v[account]; ok {
		return record, nil
	}
	return "", agent.ErrUnpaired
}
func (v testVault) Save(account, record string) error { v[account] = record; return nil }

func TestEquipmentAgentRuntime(t *testing.T) {
	f := newLab(t)
	server := f.servers[0]
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	client, err := agent.NewClient(server.URL, f.db.ID, roots)
	require.NoError(t, err)
	defer client.Close()
	vault := testVault{}
	code := f.issue(t)
	check, err := client.Pair(t.Context(), vault, code.PairingID, code.Code)
	require.ErrorIs(t, err, agent.ErrPending)
	card := places + "/" + f.place.String()
	var place dto.EquipmentWorkplace
	f.call(t, 1, "GET", card, f.adminToken, nil, 200, &place)
	require.NotNil(t, place.Pending)
	require.Equal(t, place.Pending.CheckID, check)
	f.stepUp(t, "equipment.approve")
	f.call(t, 1, "POST", "/equipment/pairings/"+code.PairingID.String()+"/approve", f.adminToken, dto.EquipmentApproval{AgentID: place.Pending.AgentID}, 204, nil)
	_, err = client.Status(t.Context(), vault)
	require.NoError(t, err)
	require.NoError(t, client.Rotate(t.Context(), vault))

	bench := New(t.TempDir(), "machine-A", Mode{})
	events := make(chan string, 16)
	runtime := agent.Runtime{API: client, Secrets: vault, Adapters: []agent.Adapter{bench}, Report: func(s string) { events <- s }}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- runtime.Run(ctx) }()
	expect := func(want string) {
		t.Helper()
		select {
		case msg := <-events:
			require.Contains(t, msg, want)
		case err := <-done:
			t.Fatalf("agent stopped: %v", err)
		case <-time.After(12 * time.Second):
			t.Fatal("agent did not report " + want)
		}
	}
	expect("передан")
	require.Eventually(t, func() bool {
		r := f.request(1, f.tenant, "GET", card, f.readerToken, nil)
		var got dto.EquipmentWorkplace
		return r.err == nil && r.code == 200 && json.UnmarshalStrict(r.data, &got) == nil && got.Online && got.LastSeen != nil && got.AgentVersion == agent.Version && got.AgentID == nil
	}, 6*time.Second, 100*time.Millisecond)
	list := func(auth string) []dto.EquipmentDevice {
		t.Helper()
		var out []dto.EquipmentDevice
		f.call(t, 1, "GET", card+"/devices", auth, nil, 200, &out)
		return out
	}
	devices := list(f.adminToken)
	require.Len(t, devices, 2)
	require.Empty(t, list(f.readerToken))
	var printer dto.EquipmentDevice
	for _, d := range devices {
		require.Equal(t, "candidate", d.State)
		require.Len(t, d.PhysicalKey, 64)
		if strings.HasPrefix(d.Adapter, p.EmulatedPrinter) {
			printer = d
		}
	}
	require.NotEmpty(t, printer.ID)
	approve := "/equipment/devices/" + printer.ID.String() + "/approve"
	decision := dto.EquipmentDeviceDecision{WorkplaceID: f.place, Version: printer.Version}
	f.call(t, 1, "POST", approve, f.readerToken, decision, 403, nil)
	f.call(t, 1, "POST", approve, f.adminToken, decision, 204, nil)
	f.call(t, 1, "POST", approve, f.adminToken, decision, 409, nil)
	visible := list(f.readerToken)
	require.Len(t, visible, 1)
	require.Empty(t, visible[0].PhysicalKey)
	require.Equal(t, "active", visible[0].State)

	// Break the HTTP connection while /wait is outstanding. The new session
	// uploads a complete snapshot without changing confirmed IDs.
	server.CloseClientConnections()
	expect("повторного")
	expect("передан")
	require.Equal(t, visible, list(f.readerToken))
	replacement := agent.Identity{HardwareID: "replacement", Adapter: p.EmulatedPrinter, Version: 1}
	bench.Replace(PrinterPort, replacement)
	expect("передан")
	require.Empty(t, list(f.readerToken))
	f.call(t, 1, "POST", approve, f.adminToken, decision, 404, nil)
	devices = list(f.adminToken)
	require.Len(t, devices, 2)
	for _, d := range devices {
		require.NotEqual(t, printer.ID, d.ID)
		require.Equal(t, "candidate", d.State)
		if d.PhysicalKey == replacement.Discovery().PhysicalKey {
			f.call(t, 1, "POST", "/equipment/devices/"+d.ID.String()+"/approve", f.adminToken, dto.EquipmentDeviceDecision{WorkplaceID: f.place, Version: d.Version}, 204, nil)
		}
	}
	require.Len(t, list(f.readerToken), 1)
	replacement.Version = 2
	bench.Replace(PrinterPort, replacement)
	expect("передан")
	require.Empty(t, list(f.readerToken))
	require.Len(t, list(f.adminToken), 1)
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(3 * time.Second):
		t.Fatal("agent failed to stop an open wait")
	}
}

func TestEquipmentInventoryAuthorization(t *testing.T) {
	f := newLab(t)
	code := f.issue(t)
	key := newKey()
	var pending dto.EquipmentEnrollment
	f.call(t, 0, "POST", machine+"pair", "Pairing "+code.PairingID.String()+"."+code.Code, dto.EquipmentPairRequest{SecretDigest: key.digest()}, 201, &pending)
	f.stepUp(t, "equipment.approve")
	f.call(t, 0, "POST", "/equipment/pairings/"+code.PairingID.String()+"/approve", f.adminToken, dto.EquipmentApproval{AgentID: pending.AgentID}, 204, nil)
	var session dto.EquipmentSession
	f.call(t, 0, "POST", machine+"sessions", key.auth(pending.AgentID), dto.EquipmentSessionRequest{ProtocolVersion: 1}, 200, &session)
	auth := "Agent " + session.Token
	d := p.Discovery{PhysicalKey: strings.Repeat("a", 64), Adapter: p.EmulatedPrinter, Version: 1}
	path := machine + "inventory"
	valid := p.Inventory{ProtocolVersion: 1, Devices: []p.Discovery{d}}
	for _, invalid := range []any{
		p.Inventory{ProtocolVersion: 2, Devices: []p.Discovery{d}},
		p.Inventory{ProtocolVersion: 1, Devices: []p.Discovery{d, d}},
		p.Inventory{ProtocolVersion: 1, Devices: make([]p.Discovery, p.MaxDevices+1)},
		map[string]any{"protocolVersion": 1, "devices": []any{map[string]any{"port": "local-only", "physicalKey": d.PhysicalKey, "adapter": d.Adapter, "version": 1}}},
	} {
		f.call(t, 0, "POST", path, auth, invalid, 400, nil)
	}
	f.call(t, 0, "POST", path, f.adminToken, valid, 401, nil)
	require.Equal(t, 401, f.request(1, f.foreign, "POST", path, auth, valid).code)
	require.Equal(t, 401, f.request(1, f.foreign, "POST", machine+"wait", auth, p.WaitRequest{AgentVersion: agent.Version}).code)
	f.call(t, 0, "POST", path, auth, valid, 204, nil)
	list := func() []dto.EquipmentDevice {
		t.Helper()
		var rows []dto.EquipmentDevice
		f.call(t, 1, "GET", places+"/"+f.place.String()+"/devices", f.adminToken, nil, 200, &rows)
		return rows
	}
	rows := list()
	require.Len(t, rows, 1)
	disable := "/equipment/devices/" + rows[0].ID.String() + "/disable"
	decision := dto.EquipmentDeviceDecision{WorkplaceID: f.place, Version: rows[0].Version}
	f.call(t, 1, "POST", disable, f.readerToken, decision, 403, nil)
	f.call(t, 1, "POST", disable, f.adminToken, decision, 204, nil)
	require.Empty(t, list())
	f.call(t, 0, "POST", path, auth, valid, 204, nil)
	reappeared := list()
	require.Len(t, reappeared, 1)
	require.NotEqual(t, rows[0].ID, reappeared[0].ID)
	require.Equal(t, "candidate", reappeared[0].State)
	f.call(t, 0, "POST", path, auth, p.Inventory{ProtocolVersion: 1, Devices: []p.Discovery{}}, 204, nil)
	require.Empty(t, list())
	f.call(t, 0, "POST", path, auth, valid, 204, nil)
	f.call(t, 0, "POST", machine+"rotate", auth, dto.EquipmentRotation{CurrentSecret: key.secret(), NextSecretDigest: newKey().digest()}, 204, nil)
	f.call(t, 1, "POST", path, auth, valid, 401, nil)
	var devices []dto.EquipmentDevice
	f.call(t, 1, "GET", places+"/"+f.place.String()+"/devices", f.adminToken, nil, 200, &devices)
	require.Len(t, devices, 1)
	f.call(t, 0, "POST", "/equipment/devices/"+devices[0].ID.String()+"/approve", f.adminToken, dto.EquipmentDeviceDecision{WorkplaceID: id.New(), Version: 1}, 404, nil)
	f.stepUp(t, "equipment.revoke")
	f.call(t, 0, "POST", "/equipment/agents/"+pending.AgentID.String()+"/revoke", f.adminToken, nil, 204, nil)
	f.call(t, 1, "GET", places+"/"+f.place.String()+"/devices", f.adminToken, nil, 200, &devices)
	require.Empty(t, devices)
}
