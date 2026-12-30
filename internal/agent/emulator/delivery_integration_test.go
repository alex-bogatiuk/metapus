//go:build integration

package emulator

import (
	"context"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/agent"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/equipmentsignal"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/equipmentworker"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	repo "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/equipment_repo"
)

type testSignals struct {
	*equipmentsignal.Relay
	waiting atomic.Int32
	drop    atomic.Bool
}

func (s *testSignals) Subscribe(tid string, uid id.ID) (<-chan struct{}, func()) {
	ch, release := s.Relay.Subscribe(tid, uid)
	s.waiting.Add(1)
	return ch, func() { s.waiting.Add(-1); release() }
}
func (s *testSignals) Publish(ctx context.Context, tid string, uid id.ID) {
	if !s.drop.Load() {
		s.Relay.Publish(ctx, tid, uid)
	}
}

type probeLab struct {
	*lab
	client  *agent.Client
	vault   testVault
	bench   *Bench
	auth    string
	devices []dto.EquipmentDevice
}

func prepare(t *testing.T, mode Mode) *probeLab {
	t.Helper()
	f := buildLab(t, true)
	roots := x509.NewCertPool()
	roots.AddCert(f.servers[0].Certificate())
	client, err := agent.NewClient(f.servers[0].URL, f.db.ID, roots)
	require.NoError(t, err)
	t.Cleanup(client.Close)
	vault := testVault{}
	code := f.issue(t)
	_, err = client.Pair(t.Context(), vault, code.PairingID, code.Code)
	require.ErrorIs(t, err, agent.ErrPending)
	var place dto.EquipmentWorkplace
	card := places + "/" + f.place.String()
	f.call(t, 1, "GET", card, f.adminToken, nil, 200, &place)
	f.stepUp(t, "equipment.approve")
	f.call(t, 1, "POST", "/equipment/pairings/"+code.PairingID.String()+"/approve", f.adminToken, dto.EquipmentApproval{AgentID: place.Pending.AgentID}, 204, nil)
	var saved struct {
		Current string `json:"current"`
	}
	require.NoError(t, json.Unmarshal([]byte(vault[client.Account()]), &saved))
	var session dto.EquipmentSession
	f.call(t, 0, "POST", machine+"sessions", "Installation "+place.Pending.AgentID.String()+"."+saved.Current, dto.EquipmentSessionRequest{ProtocolVersion: 1}, 200, &session)
	x := &probeLab{lab: f, client: client, vault: vault, auth: "Agent " + session.Token, bench: New(t.TempDir(), "machine", mode)}
	targets, err := agent.Discover(t.Context(), []agent.Adapter{x.bench})
	require.NoError(t, err)
	inv := p.Inventory{ProtocolVersion: 1}
	for _, target := range targets {
		inv.Devices = append(inv.Devices, target.Discovery())
	}
	f.call(t, 0, "POST", machine+"inventory", x.auth, inv, 204, nil)
	f.call(t, 1, "GET", card+"/devices", f.adminToken, nil, 200, &x.devices)
	require.Len(t, x.devices, 2)
	for _, d := range x.devices {
		f.call(t, 1, "POST", "/equipment/devices/"+d.ID.String()+"/approve", f.adminToken, dto.EquipmentDeviceDecision{WorkplaceID: f.place, Version: d.Version}, 204, nil)
	}
	f.call(t, 1, "GET", card+"/devices", f.operator, nil, 200, &x.devices)
	require.Len(t, x.devices, 2)
	return x
}
func (f *probeLab) check(i int, token, key string) reply {
	d := f.devices[i]
	return f.request(1, f.tenant, "POST", "/equipment/devices/"+d.ID.String()+"/check", token, dto.EquipmentProbeRequest{WorkplaceID: f.place, BindingVersion: 1, SettingsVersion: d.Version}, key)
}
func (f *probeLab) enqueue(t *testing.T, i int, key string) id.ID {
	t.Helper()
	r := f.check(i, f.operator, key)
	require.NoError(t, r.err)
	require.Equal(t, 202, r.code, string(r.data))
	var out dto.EquipmentAccepted
	require.NoError(t, json.UnmarshalStrict(r.data, &out))
	return out.JobID
}
func (f *probeLab) job(t *testing.T, uid id.ID) dto.EquipmentJob {
	t.Helper()
	var job dto.EquipmentJob
	f.call(t, 1, "GET", "/equipment/jobs/"+uid.String(), f.operator, nil, 200, &job)
	return job
}
func (f *probeLab) observed(uid id.ID, code, state string) bool {
	r := f.request(1, f.tenant, "GET", "/equipment/jobs/"+uid.String(), f.operator, nil)
	var job dto.EquipmentJob
	return r.code == 200 && r.err == nil && json.UnmarshalStrict(r.data, &job) == nil && job.DeviceState == state && job.ResultCode == code
}
func (f *probeLab) tick(t *testing.T) {
	t.Helper()
	ctx := tenant.WithTxManager(tenant.WithTenant(t.Context(), &tenant.Tenant{ID: f.tenant}), f.db.Tx)
	w := equipmentworker.Worker{Store: repo.New(nil, nil), Signals: f.signals[0]}
	require.NoError(t, w.Tick(ctx))
}

func TestEquipmentLifecycle(t *testing.T) {
	f := prepare(t, Mode{})
	require.Equal(t, 403, f.check(0, f.readerToken, "invalid").code)
	require.Equal(t, 403, f.check(0, f.adminToken, "invalid").code)
	require.Equal(t, 400, f.check(0, f.operator, "").code)
	job := f.enqueue(t, 0, "click")
	require.Equal(t, job, f.enqueue(t, 0, "click"))
	require.Equal(t, 409, f.check(1, f.operator, "click").code)
	req := p.EquipmentClaimRequest{Busy: []id.ID{}}
	f.call(t, 0, "POST", machine+"claim", f.auth, p.EquipmentClaimRequest{Busy: []id.ID{f.devices[0].ID}}, 204, nil)
	claims := make(chan reply, 2)
	for i := range 2 {
		go func() { claims <- f.request(i, f.tenant, "POST", machine+"claim", f.auth, req) }()
	}
	a, b := <-claims, <-claims
	if a.code != 200 {
		a, b = b, a
	}
	require.Equal(t, 200, a.code)
	require.Equal(t, 204, b.code)
	var d p.EquipmentDelivery
	require.NoError(t, json.UnmarshalStrict(a.data, &d))
	l := d.Lease()
	path := machine + "attempts/" + l.AttemptID.String() + "/"
	invalid := l
	invalid.LeaseToken = newKey().secret()
	f.call(t, 0, "POST", path+"start", f.auth, invalid, 409, nil)
	invalid = l
	invalid.Fingerprint = strings.Repeat("b", 64)
	f.call(t, 0, "POST", path+"start", f.auth, invalid, 409, nil)
	var out p.EquipmentStart
	f.call(t, 0, "POST", path+"start", f.auth, l, 200, &out)
	require.True(t, out.Execute)
	f.call(t, 1, "POST", path+"start", f.auth, l, 200, &out)
	require.False(t, out.Execute)
	var renew p.Renewal
	f.call(t, 1, "POST", path+"renew", f.auth, l, 200, &renew)
	require.False(t, *renew.CancelRequested)
	st := f.job(t, job)
	require.False(t, st.CancelRequested)
	f.call(t, 1, "POST", "/equipment/jobs/"+job.String()+"/cancel", f.operator, dto.EquipmentCancel{Version: st.Version}, 204, nil)
	afterCancel := f.job(t, job)
	require.Equal(t, "running", afterCancel.Status)
	require.True(t, afterCancel.CancelRequested)
	f.call(t, 0, "POST", path+"renew", f.auth, l, 200, &renew)
	require.True(t, *renew.CancelRequested)
	result := p.EquipmentCompletion{Lease: l, Reply: p.Result{Attempt: l.Attempt, Outcome: p.Succeeded, Code: p.StatusRead}}
	result.Reply.Result, _ = json.Marshal(p.Status{PhysicalID: "foreign", State: "ready"})
	f.call(t, 1, "POST", path+"result", f.auth, result, 409, nil)
	result.Reply.Result, _ = json.Marshal(p.Status{PhysicalID: l.PhysicalKey, State: "ready"})
	for i := range 2 {
		f.call(t, i, "POST", path+"result", f.auth, result, 204, nil)
	}
	result.Reply.Result, _ = json.Marshal(p.Status{PhysicalID: l.PhysicalKey, State: "offline"})
	f.call(t, 0, "POST", path+"result", f.auth, result, 409, nil)
	require.Equal(t, "ready", f.job(t, job).DeviceState)
	var count int
	require.NoError(t, f.db.Pool.QueryRow(t.Context(), "SELECT count(*) FROM sys_outbox WHERE aggregate_id=$1", job).Scan(&count))
	require.Equal(t, 1, count)
}

type observingAdapter struct {
	*Bench
	calls chan string
}

func (a *observingAdapter) Check(ctx context.Context, port string, d agent.Identity) (p.Status, error) {
	a.calls <- port
	return a.Bench.Check(ctx, port, d)
}

func (f *probeLab) run(t *testing.T) *observingAdapter {
	t.Helper()
	a := &observingAdapter{Bench: f.bench, calls: make(chan string, 10)}
	r := agent.Runtime{API: f.client, Secrets: f.vault, Adapters: []agent.Adapter{a}}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			require.ErrorIs(t, err, context.Canceled)
		case <-time.After(4 * time.Second):
			t.Error("runtime did not stop")
		}
	})
	require.Eventually(t, func() bool { return f.signals[0].waiting.Load() > 0 }, 4*time.Second, 20*time.Millisecond)
	return a
}

func TestEquipmentDeliveryAcrossReplicas(t *testing.T) {
	f := prepare(t, Mode{Delay: 3500 * time.Millisecond})
	a := f.run(t)
	first := f.enqueue(t, 0, "a")
	select {
	case <-a.calls:
	case <-time.After(2 * time.Second):
		t.Fatal("no wakeup from the second replica")
	}
	require.Eventually(t, func() bool { return f.signals[0].waiting.Load() > 0 }, time.Second, 10*time.Millisecond)
	second := f.enqueue(t, 1, "b")
	select {
	case <-a.calls:
	case <-time.After(2 * time.Second):
		t.Fatal("second device was blocked")
	}
	require.Equal(t, "running", f.job(t, first).Status)
	for _, job := range []id.ID{first, second} {
		require.Eventually(t, func() bool { return f.observed(job, p.StatusRead, "ready") }, 6*time.Second, 60*time.Millisecond)
		var renewed bool
		require.NoError(t, f.db.Pool.QueryRow(t.Context(), `SELECT lease_until>started_at+interval '11 seconds' FROM sys_equipment_attempts WHERE equipment_job_id=$1`, job).Scan(&renewed))
		require.True(t, renewed)
	}
	require.Empty(t, a.calls)
}

func TestEquipmentDeliveryLostSignal(t *testing.T) {
	f := prepare(t, Mode{Refuse: true})
	a := f.run(t)
	f.signals[1].drop.Store(true)
	job := f.enqueue(t, 0, "no-signal")
	require.Equal(t, "queued", f.job(t, job).Status)
	f.exec(t, "UPDATE sys_equipment_jobs SET created_at=created_at-interval '6 seconds' WHERE id=$1", job)
	f.tick(t)
	select {
	case <-a.calls:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not wake the agent")
	}
	require.Eventually(t, func() bool { return f.observed(job, p.Unavailable, "") }, 3*time.Second, 50*time.Millisecond)
	require.Equal(t, "failed", f.job(t, job).Status)
}

func TestEquipmentRecovery(t *testing.T) {
	f := prepare(t, Mode{})
	job := f.enqueue(t, 0, "lease")
	claim := func() p.EquipmentLease {
		var d p.EquipmentDelivery
		f.call(t, 1, "POST", machine+"claim", f.auth, p.EquipmentClaimRequest{Busy: []id.ID{}}, 200, &d)
		return d.Lease()
	}
	expire := func(l p.EquipmentLease) {
		f.exec(t, "UPDATE sys_equipment_attempts SET lease_until=now()-interval '1 second' WHERE id=$1", l.AttemptID)
		f.tick(t)
	}
	l := claim()
	expire(l)
	require.Equal(t, "queued", f.job(t, job).Status)
	f.call(t, 0, "POST", machine+"attempts/"+l.AttemptID.String()+"/start", f.auth, l, 409, nil)
	for range 2 {
		l = claim()
		f.call(t, 1, "POST", machine+"attempts/"+l.AttemptID.String()+"/start", f.auth, l, 200, nil)
		expire(l)
	}
	require.Equal(t, "lease_expired", f.job(t, job).ResultCode)
	deadline := f.enqueue(t, 1, "deadline")
	f.exec(t, "UPDATE sys_equipment_jobs SET created_at=now()-interval '31 seconds',start_before=now()-interval '1 second' WHERE id=$1", deadline)
	f.tick(t)
	require.Equal(t, "start_deadline", f.job(t, deadline).ResultCode)
	cancelled := f.enqueue(t, 0, "cancel")
	l = claim()
	f.call(t, 0, "POST", "/equipment/jobs/"+cancelled.String()+"/cancel", f.operator, dto.EquipmentCancel{Version: 2}, 204, nil)
	f.call(t, 1, "POST", machine+"attempts/"+l.AttemptID.String()+"/start", f.auth, l, 409, nil)
	require.Equal(t, "cancelled", f.job(t, cancelled).Status)
	f.enqueue(t, 0, "rbac")
	l = claim()
	f.exec(t, "DELETE FROM auth_user_roles WHERE user_id=$1", f.operatorUser)
	f.call(t, 0, "POST", machine+"attempts/"+l.AttemptID.String()+"/start", f.auth, l, 403, nil)
}

func TestEquipmentShutdownAndIdlePool(t *testing.T) {
	f := prepare(t, Mode{})
	srv := f.servers[0]
	dst, err := url.Parse(srv.URL)
	require.NoError(t, err)
	proxy := httputil.NewSingleHostReverseProxy(dst)
	transport := srv.Client().Transport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	defer transport.CloseIdleConnections()
	proxy.Transport = transport
	edge := httptest.NewTLSServer(proxy)
	defer edge.Close()
	f.servers[0] = edge
	wait := func() reply {
		return f.request(0, f.tenant, "POST", machine+"wait", f.auth, p.WaitRequest{AgentVersion: agent.Version})
	}
	result := make(chan reply, 1)
	start := time.Now()
	go func() { result <- wait() }()
	require.Eventually(t, func() bool { return f.signals[0].waiting.Load() > 0 && f.managers[0].Stats().TotalPools == 0 }, 6*time.Second, 50*time.Millisecond)
	r := <-result
	require.NoError(t, r.err)
	require.Equal(t, 204, r.code)
	require.GreaterOrEqual(t, time.Since(start), 25*time.Second)
	require.Zero(t, f.managers[0].Stats().TotalPools)
	go func() { result <- wait() }()
	require.Eventually(t, func() bool { return f.signals[0].waiting.Load() > 0 }, time.Second, 20*time.Millisecond)
	// Match the API bootstrap. Shutdown must stop the relay before it
	// waits for active handlers, despite a live proxy connection.
	srv.Config.RegisterOnShutdown(f.stop[0])
	shutdown, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	require.NoError(t, srv.Config.Shutdown(shutdown))
	select {
	case r := <-result:
		require.Equal(t, 503, r.code)
	case <-time.After(2 * time.Second):
		t.Fatal("wait blocked shutdown")
	}
}

func TestEquipmentDeliveryLostStart(t *testing.T) {
	f := prepare(t, Mode{})
	upstream := f.servers[0]
	dst, err := url.Parse(upstream.URL)
	require.NoError(t, err)
	proxy := httputil.NewSingleHostReverseProxy(dst)
	proxy.Transport = upstream.Client().Transport
	var starts atomic.Int32
	lost := make(chan struct{})
	proxy.ModifyResponse = func(res *http.Response) error {
		if strings.HasSuffix(res.Request.URL.Path, "/start") && res.StatusCode == http.StatusOK && starts.Add(1) == 1 {
			res.StatusCode = http.StatusBadGateway
			close(lost)
		}
		return nil
	}
	edge := httptest.NewTLSServer(proxy)
	t.Cleanup(edge.Close)
	roots := x509.NewCertPool()
	roots.AddCert(edge.Certificate())
	client, err := agent.NewClient(edge.URL, f.db.ID, roots)
	require.NoError(t, err)
	t.Cleanup(client.Close)
	f.vault[client.Account()] = f.vault[f.client.Account()]
	f.client = client
	a := f.run(t)
	job := f.enqueue(t, 0, "lost-start")
	select {
	case <-lost:
	case <-time.After(4 * time.Second):
		t.Fatal("start not received")
	}
	require.Equal(t, "running", f.job(t, job).Status)
	require.Eventually(t, func() bool { return f.signals[0].waiting.Load() > 0 }, 4*time.Second, 30*time.Millisecond)
	require.Empty(t, a.calls)
	require.EqualValues(t, 1, starts.Load())

	// Simulate the worker being absent when the lease expires. A new
	// process has only persisted state; it must not replay the old start.
	f.exec(t, "UPDATE sys_equipment_attempts SET lease_until=now()-interval '1 second' WHERE equipment_job_id=$1", job)
	worker := equipmentworker.Worker{Store: repo.New(nil, nil), Signals: f.signals[1]}
	ctx, cancel := context.WithCancel(tenant.WithTxManager(tenant.WithTenant(t.Context(), &tenant.Tenant{ID: f.tenant}), f.db.Tx))
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	defer func() { cancel(); require.ErrorIs(t, <-done, context.Canceled) }()
	require.Eventually(t, func() bool { return f.observed(job, p.StatusRead, "ready") }, 7*time.Second, 60*time.Millisecond)
	require.Len(t, a.calls, 1)
	require.EqualValues(t, 2, starts.Load())
	var attempts int
	require.NoError(t, f.db.Pool.QueryRow(t.Context(), "SELECT count(*) FROM sys_equipment_attempts WHERE equipment_job_id=$1", job).Scan(&attempts))
	require.Equal(t, 2, attempts)
}

func TestEquipmentRecoveryPairings(t *testing.T) {
	f := &probeLab{lab: buildLab(t, true)}
	for _, pending := range []bool{false, true} {
		code := f.issue(t)
		var reply dto.EquipmentEnrollment
		if pending {
			f.call(t, 1, "POST", machine+"pair", "Pairing "+code.PairingID.String()+"."+code.Code, dto.EquipmentPairRequest{SecretDigest: newKey().digest()}, 201, &reply)
		}
		f.exec(t, "UPDATE sys_equipment_pairings SET expires_at=now() WHERE id=$1", code.PairingID)
		f.tick(t)
		var status string
		require.NoError(t, f.db.Pool.QueryRow(t.Context(), "SELECT status FROM sys_equipment_pairings WHERE id=$1", code.PairingID).Scan(&status))
		require.Equal(t, "expired", status)
		if pending {
			require.NoError(t, f.db.Pool.QueryRow(t.Context(), "SELECT status FROM sys_equipment_agents WHERE id=$1", reply.AgentID).Scan(&status))
			require.Equal(t, "revoked", status)
		}
	}
}

func TestEquipmentLeaseFences(t *testing.T) {
	f := prepare(t, Mode{})
	first := f.enqueue(t, 0, "race")
	claim := func() p.EquipmentLease {
		var d p.EquipmentDelivery
		f.call(t, 1, "POST", machine+"claim", f.auth, p.EquipmentClaimRequest{Busy: []id.ID{}}, 200, &d)
		return d.Lease()
	}
	l := claim()
	path := machine + "attempts/" + l.AttemptID.String() + "/start"
	gate := make(chan struct{})
	start, cancel := make(chan reply, 1), make(chan reply, 1)
	go func() { <-gate; start <- f.request(0, f.tenant, "POST", path, f.auth, l) }()
	go func() {
		<-gate
		cancel <- f.request(1, f.tenant, "POST", "/equipment/jobs/"+first.String()+"/cancel", f.operator, dto.EquipmentCancel{Version: 2})
	}()
	close(gate)
	a, b := <-start, <-cancel
	require.NoError(t, a.err)
	require.NoError(t, b.err)
	if b.code == 204 {
		require.Equal(t, 409, a.code)
		require.Equal(t, "cancelled", f.job(t, first).Status)
	} else {
		require.Equal(t, 409, b.code)
		require.Equal(t, 200, a.code)
		require.Equal(t, "running", f.job(t, first).Status)
	}
	second := f.enqueue(t, 1, "switch")
	l = claim()
	path = machine + "attempts/" + l.AttemptID.String() + "/start"
	t.Setenv("EQUIPMENT_DISPATCH_ENABLED", "false")
	f.call(t, 0, "POST", path, f.auth, l, 409, nil)
	t.Setenv("EQUIPMENT_DISPATCH_ENABLED", "true")
	f.exec(t, "UPDATE sys_equipment_devices SET settings_version=settings_version+1 WHERE id=$1", f.devices[1].ID)
	f.call(t, 1, "POST", path, f.auth, l, 409, nil)
	f.tick(t)
	require.Equal(t, "cancelled", f.job(t, second).Status)
}

func TestEquipmentDeliveryTimeout(t *testing.T) {
	f := prepare(t, Mode{Delay: 8 * time.Second})
	a := f.run(t)
	job := f.enqueue(t, 0, "slow-reader")
	select {
	case <-a.calls:
	case <-time.After(4 * time.Second):
		t.Fatal("no driver call")
	}
	require.Eventually(t, func() bool { return f.observed(job, p.Timeout, "") }, 7*time.Second, 100*time.Millisecond)
	require.Equal(t, "failed", f.job(t, job).Status)
	f.tick(t)
	require.Empty(t, a.calls)
}

func TestEquipmentDeliveryRevokedDuringRead(t *testing.T) {
	f := prepare(t, Mode{})
	job := f.enqueue(t, 0, "before-revoke")
	var d p.EquipmentDelivery
	f.call(t, 1, "POST", machine+"claim", f.auth, p.EquipmentClaimRequest{Busy: []id.ID{}}, 200, &d)
	l := d.Lease()
	path := machine + "attempts/" + l.AttemptID.String() + "/"
	f.call(t, 0, "POST", path+"start", f.auth, l, 200, nil)
	var place dto.EquipmentWorkplace
	f.call(t, 0, "GET", places+"/"+f.place.String(), f.adminToken, nil, 200, &place)
	require.NotNil(t, place.AgentID)
	f.stepUp(t, "equipment.revoke")
	f.call(t, 1, "POST", "/equipment/agents/"+place.AgentID.String()+"/revoke", f.adminToken, nil, 204, nil)
	status, err := json.Marshal(p.Status{PhysicalID: l.PhysicalKey, State: "ready"})
	require.NoError(t, err)
	result := p.EquipmentCompletion{Lease: l, Reply: p.Result{Attempt: l.Attempt, Outcome: p.Succeeded, Code: p.StatusRead, Result: status}}
	f.call(t, 0, "POST", path+"renew", f.auth, l, 401, nil)
	f.call(t, 0, "POST", path+"result", f.auth, result, 401, nil)
	f.tick(t)
	current := f.job(t, job)
	require.Equal(t, "cancelled", current.Status)
	require.Empty(t, current.DeviceState)
}

func TestEquipmentMarking(t *testing.T) {
	for _, decision := range []string{"allow", "deny"} {
		t.Run(decision, func(t *testing.T) {
			f := prepare(t, Mode{MarkingDecision: decision, LocalModule: decision == "deny"})
			f.run(t)
			var device dto.EquipmentDevice
			for _, d := range f.devices {
				if slices.Contains(d.Capabilities, "marking.check@1") {
					device = d
				}
			}
			require.False(t, id.IsNil(device.ID), f.devices)
			req := dto.EquipmentProbeRequest{WorkplaceID: f.place, BindingVersion: 1, SettingsVersion: device.Version, Marking: &p.MarkingRequest{Checkout: id.New(), Revision: "rev-1", Code: "0104601234567893215AbC123456789\x1d93abcd", QuantityScaled: 45000, Unit: "112"}}
			send := func() reply {
				return f.request(1, f.tenant, "POST", "/equipment/devices/"+device.ID.String()+"/check", f.operator, req, "marking-1")
			}
			r := send()
			require.Equal(t, 202, r.code, string(r.data))
			var accepted dto.EquipmentAccepted
			require.NoError(t, json.UnmarshalStrict(r.data, &accepted))
			require.JSONEq(t, string(r.data), string(send().data))
			req.Marking.QuantityScaled++
			require.NotEqual(t, 202, send().code)
			require.Eventually(t, func() bool { return f.observed(accepted.JobID, p.MarkingChecked, "") }, 8*time.Second, 50*time.Millisecond)
			job := f.job(t, accepted.JobID)
			require.NotNil(t, job.Marking)
			require.Equal(t, decision, job.Marking.Decision)
			require.NotEmpty(t, job.Marking.Reference)
			require.Equal(t, map[string]string{"allow": "emulator.online", "deny": "emulator.local"}[decision], job.Marking.Source)
		})
	}
}
