//go:build integration

package crypto_worker

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/logger"
)

// panickingDriver watches one network and panics in the runtime status loop,
// a child goroutine of the processor, while its watcher runs.
type panickingDriver struct {
	crypto.NetworkDriver
	network  crypto.NetworkRef
	watching chan struct{}
	stopped  atomic.Bool
	closed   chan bool
}

func (d *panickingDriver) Network() crypto.NetworkRef { return d.network }
func (d *panickingDriver) Capabilities() crypto.ChainFamilyCapabilities {
	return crypto.ChainFamilyCapabilities{Family: d.network.Family, SequenceModel: crypto.SequenceAccount, WalletProvisioning: crypto.WalletProvisioningUnsupported,
		ExternalResourceMode: crypto.ExternalResourceNone, CheckpointTimeUnit: crypto.CheckpointUnixSeconds, TokenAccountModel: crypto.TokenAccountSameAddress,
		RequiredRPCRoles: []string{"fullnode"}, MinWatcherLagSeconds: 60}
}
func (*panickingDriver) TokenAccounts() crypto.TokenAccountLifecycle { return nil }
func (d *panickingDriver) NetworkWatchers(context.Context, crypto.NetworkRef, []crypto.AssetRef, []string) ([]crypto.ManagedWatcher, error) {
	return []crypto.ManagedWatcher{d}, nil
}
func (*panickingDriver) ReplaceMonitoredAddresses([]string) {}
func (d *panickingDriver) Start(ctx context.Context, _ crypto.BlockchainEventSink) error {
	close(d.watching)
	<-ctx.Done()
	d.stopped.Store(true)
	return ctx.Err()
}
func (d *panickingDriver) ProbeRuntime(context.Context) {
	<-d.watching
	panic("status loop defect")
}

// Close reports whether the watcher had stopped using the driver.
func (d *panickingDriver) Close() { d.closed <- d.stopped.Load() }

type panickingDriverBuilder struct{ driver *panickingDriver }

func (b panickingDriverBuilder) Build(_ context.Context, networks []crypto.NetworkRef, _ crypto.FamilyWalletDeriverResolver) (*crypto.ChainDriverRegistry, error) {
	b.driver.network = networks[0]
	drivers := crypto.NewChainDriverRegistry()
	return drivers, drivers.Register(b.driver)
}

func TestProcessorReturnsPanicOfItsLoopAfterTheOthersStop(t *testing.T) {
	f := newCustodyFixture(t)
	driver := &panickingDriver{watching: make(chan struct{}), closed: make(chan bool, 1)}
	processor := NewCryptoProcessor(CryptoProcessorConfig{TenantID: "panic", DriverRegistryBuilder: panickingDriverBuilder{driver},
		ApprovalPolicyPublicKey: e2eApprovalKey(t), IntentSigningPublicKey: e2eApprovalKey(t),
		RiskAssessmentSigningPublicKey: e2eApprovalKey(t), PolicyDecisionSigningPublicKey: e2eApprovalKey(t),
		AdminApprovalSigningPublicKey: e2eApprovalKey(t), RiskApprovalSigningPublicKey: e2eApprovalKey(t)}, logger.Default())
	processor.walletDerivers = &crypto.FamilyWalletDeriverRegistry{}

	done := make(chan error, 1)
	go func() { done <- processor.Start(f.ctx) }()
	select {
	case err := <-done:
		require.ErrorContains(t, err, "panic: status loop defect")
	case <-time.After(30 * time.Second):
		t.Fatal("the processor keeps running without one of its loops")
	}
	require.True(t, <-driver.closed, "the driver is closed only after its watcher stops")
}
