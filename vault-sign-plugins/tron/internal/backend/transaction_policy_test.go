package backend

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"
	"vault-plugin-secrets-tron/internal/tron"

	"github.com/fbsobreira/gotron-sdk/pkg/address"
	"github.com/fbsobreira/gotron-sdk/pkg/proto/core"
	"github.com/hashicorp/vault/sdk/logical"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

const policyTenant = "00000000-0000-0000-0000-000000000001"

func TestTransactionPolicyWriteRequiresNextRevisionAndCeilings(t *testing.T) {
	ctx := context.Background()
	b, storage := testBackend(t, ctx)
	configureTenant(t, ctx, b, storage, policyTenant) // writes revision 1

	resp := configureTransactionPolicy(t, ctx, b, storage, policyTenant, 1, map[string]any{}, nil)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "revision")

	resp = configureTransactionPolicy(t, ctx, b, storage, policyTenant, 2, map[string]any{}, map[string]any{"max_fee_limit_sun": tron.CeilingFeeLimitSun + 1})
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "max_fee_limit_sun")

	resp = configureTransactionPolicy(t, ctx, b, storage, policyTenant, 2, map[string]any{"tron_mainnet": []any{"bogus"}}, nil)
	require.True(t, resp.IsError())

	resp = configureTransactionPolicy(t, ctx, b, storage, policyTenant, 2, map[string]any{}, map[string]any{"fee_window_hour_sun": int64(5_000_000)})
	require.False(t, resp.IsError(), resp.Error())
	assert.Equal(t, int64(5_000_000), resp.Data["fee_window_hour_sun"])
	assert.Equal(t, tron.CeilingFeeWindowDaySun, resp.Data["fee_window_day_sun"])

	readiness, err := b.HandleRequest(ctx, &logical.Request{Operation: logical.ReadOperation, Path: "tenants/" + policyTenant + "/config/readiness", Storage: storage})
	require.NoError(t, err)
	assert.Equal(t, true, readiness.Data["transaction_policy_configured"])
	assert.Equal(t, 2, readiness.Data["transaction_policy_revision"])
}

func TestSignFailsClosedWithoutTransactionPolicy(t *testing.T) {
	ctx := context.Background()
	b, storage := testBackend(t, ctx)
	keys, _ := configureTenant(t, ctx, b, storage, policyTenant)
	require.NoError(t, storage.Delete(ctx, transactionPolicyConfigKey(policyTenant)))

	resp := signNativeFunding(t, ctx, b, storage, keys, "no-policy", 1, 2_000_000)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "transaction policy is not configured")
}

// Slow drain: each transaction stays under the per-transaction cap, but the
// tenant fee window stops the series. Exact retries are not counted again.
func TestFeeWindowStopsSlowDrain(t *testing.T) {
	ctx := context.Background()
	b, storage := testBackend(t, ctx)
	keys, _ := configureTenant(t, ctx, b, storage, policyTenant)
	// One native transfer is estimated at ~1.37 TRX; allow two per hour.
	resp := configureTransactionPolicy(t, ctx, b, storage, policyTenant, 2, map[string]any{}, map[string]any{"fee_window_hour_sun": int64(3_000_000)})
	require.False(t, resp.IsError(), resp.Error())

	first := signNativeFunding(t, ctx, b, storage, keys, "drain", 1, 2_000_000)
	require.False(t, first.IsError(), first.Error())
	retry := signNativeFunding(t, ctx, b, storage, keys, "drain", 1, 2_000_000)
	require.False(t, retry.IsError(), retry.Error())
	second := signNativeFunding(t, ctx, b, storage, keys, "drain", 2, 2_000_000)
	require.False(t, second.IsError(), second.Error())

	third := signNativeFunding(t, ctx, b, storage, keys, "drain", 3, 2_000_000)
	require.True(t, third.IsError())
	assert.Contains(t, third.Error().Error(), "hourly fee window exhausted")
}

func TestFeeWindowExpiresAfterAnHourAndADay(t *testing.T) {
	ctx := context.Background()
	storage := &logical.InmemStorage{}
	policy := tron.TransactionPolicy{FeeWindowHourSun: 10, FeeWindowDaySun: 15}
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	require.NoError(t, reserveFee(ctx, storage, policyTenant, policy, 10, start))
	require.ErrorContains(t, reserveFee(ctx, storage, policyTenant, policy, 1, start.Add(59*time.Minute)), "hourly")
	require.NoError(t, reserveFee(ctx, storage, policyTenant, policy, 5, start.Add(61*time.Minute)))
	require.ErrorContains(t, reserveFee(ctx, storage, policyTenant, policy, 1, start.Add(3*time.Hour)), "daily")
	require.NoError(t, reserveFee(ctx, storage, policyTenant, policy, 10, start.Add(24*time.Hour+time.Minute)))
}

func TestActivationOnlyToDerivedTenantWallet(t *testing.T) {
	ctx := context.Background()
	b, storage := testBackend(t, ctx)
	keys, _ := configureTenant(t, ctx, b, storage, policyTenant)
	source := deriveWallet(t, ctx, b, storage, policyTenant, "tron_mainnet", "m/44'/195'/0'/0/40")
	derived := deriveWallet(t, ctx, b, storage, policyTenant, "tron_mainnet", "m/44'/195'/0'/0/41")
	external := mustGenerateWallet(t)
	now := time.Now().UTC()

	for _, test := range []struct {
		name, destination string
		wantError         bool
	}{
		{"derived", derived["address"], false},
		{"external", external.Address, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			auth := testAuthorization("auth-activation-"+test.name, policyTenant, source["address"], test.destination, source["vault_key_id"], 0, now.Add(10*time.Minute))
			auth.Purpose, auth.MerchantID, auth.BasisType = "activation", nil, "CryptoWalletActivation"
			auth.AmountMinorUnits = tron.NewRawAmountFromInt64(0)
			unsigned := makeAccountCreateUnsignedTx(t, source["address"], test.destination, now.Add(5*time.Minute))
			bindBackendFingerprint(t, &auth, unsigned)
			resp := signTx(t, ctx, b, storage, policyTenant, signAuthorization(t, auth, keys.authPriv), tron.ApprovalBundle{}, unsigned)
			if test.wantError {
				require.True(t, resp.IsError())
				assert.Contains(t, resp.Error().Error(), "activation policy denied")
				return
			}
			require.False(t, resp.IsError(), resp.Error())
		})
	}
}

func TestTreasuryWithdrawalOnlyToExternalAddress(t *testing.T) {
	ctx := context.Background()
	b, storage := testBackend(t, ctx)
	keys, _ := configureTenant(t, ctx, b, storage, policyTenant)
	source := deriveWallet(t, ctx, b, storage, policyTenant, "tron_mainnet", "m/44'/195'/0'/0/50")
	managed := deriveWallet(t, ctx, b, storage, policyTenant, "tron_mainnet", "m/44'/195'/0'/0/51")
	now := time.Now().UTC()

	auth := testAuthorization("auth-treasury-managed", policyTenant, source["address"], managed["address"], source["vault_key_id"], 1_000_000, now.Add(10*time.Minute))
	auth.Purpose, auth.MerchantID, auth.BasisType = "treasury_withdrawal", nil, "TreasuryWithdrawal"
	bundle := attachBackendApprovalBundle(t, &auth, keys, now)
	unsigned := makeNativeUnsignedTx(t, source["address"], managed["address"], auth.AmountMinorUnits, now.Add(5*time.Minute))
	bindBackendFingerprint(t, &auth, unsigned)
	resp := signTx(t, ctx, b, storage, policyTenant, signAuthorization(t, auth, keys.authPriv), bundle, unsigned)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "external to managed custody")
}

func signNativeFunding(t *testing.T, ctx context.Context, b logical.Backend, storage logical.Storage, keys backendSigningKeys, name string, index int, amount int64) *logical.Response {
	t.Helper()
	source := deriveWallet(t, ctx, b, storage, policyTenant, "tron_mainnet", "m/44'/195'/0'/0/60")
	destination := deriveWallet(t, ctx, b, storage, policyTenant, "tron_mainnet", fmt.Sprintf("m/44'/195'/0'/0/%d", 60+index))
	expires := time.Now().UTC().Truncate(time.Minute).Add(10 * time.Minute)
	auth := testAuthorization(fmt.Sprintf("auth-%s-%d", name, index), policyTenant, source["address"], destination["address"], source["vault_key_id"], amount, expires)
	auth.Purpose, auth.MerchantID, auth.BasisType = "native_funding", nil, "CryptoNativeFunding"
	unsigned := makeNativeUnsignedTx(t, source["address"], destination["address"], amount, expires.Add(-5*time.Minute))
	bindBackendFingerprint(t, &auth, unsigned)
	return signTx(t, ctx, b, storage, policyTenant, signAuthorization(t, auth, keys.authPriv), tron.ApprovalBundle{}, unsigned)
}

func makeAccountCreateUnsignedTx(t *testing.T, source, destination string, expiresAt time.Time) tron.UnsignedTransaction {
	t.Helper()
	sourceAddress, err := address.Base58ToAddress(source)
	require.NoError(t, err)
	destinationAddress, err := address.Base58ToAddress(destination)
	require.NoError(t, err)
	value, err := proto.Marshal(&core.AccountCreateContract{OwnerAddress: sourceAddress.Bytes(), AccountAddress: destinationAddress.Bytes()})
	require.NoError(t, err)
	raw := &core.TransactionRaw{
		RefBlockBytes: []byte{0x00, 0x01}, RefBlockHash: []byte{2, 3, 4, 5, 6, 7, 8, 9},
		Expiration: expiresAt.UnixMilli(), Timestamp: expiresAt.Add(-5 * time.Minute).UnixMilli(),
		Contract: []*core.Transaction_Contract{{Type: core.Transaction_Contract_AccountCreateContract,
			Parameter: &anypb.Any{TypeUrl: "type.googleapis.com/protocol.AccountCreateContract", Value: value}}},
	}
	rawBytes, err := proto.Marshal(raw)
	require.NoError(t, err)
	rawJSON, err := protojson.Marshal(raw)
	require.NoError(t, err)
	txID := sha256.Sum256(rawBytes)
	return tron.UnsignedTransaction{TxID: hex.EncodeToString(txID[:]), RawDataHex: hex.EncodeToString(rawBytes), RawData: rawJSON, Visible: true}
}
