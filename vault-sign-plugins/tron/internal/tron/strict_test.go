package tron

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"math/big"
	"os"
	"testing"
	"time"
	"vault-plugin-secrets-tron/internal/json"

	"github.com/fbsobreira/gotron-sdk/pkg/address"
	"github.com/fbsobreira/gotron-sdk/pkg/proto/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

// Real Nile transactions from block 72026431 (the same block the Metapus
// receipt decoder is tested on). They prove that the deterministic Go
// re-encoding reproduces java-tron bytes, so the canonical check does not
// reject transactions built by real nodes.
func TestStrictRawAcceptsRealNileTransactions(t *testing.T) {
	payload, err := os.ReadFile("testdata/nile-72026431-transactions.json")
	require.NoError(t, err)
	var txs []struct {
		TxID       string `json:"txID"`
		RawDataHex string `json:"raw_data_hex"`
		Type       string `json:"type"`
	}
	require.NoError(t, json.Unmarshal(payload, &txs))
	require.Len(t, txs, 8)
	supported := 0
	for _, tx := range txs {
		rawBytes, err := hex.DecodeString(tx.RawDataHex)
		require.NoError(t, err)
		sum := sha256.Sum256(rawBytes)
		require.Equal(t, tx.TxID, hex.EncodeToString(sum[:]))

		raw := &core.TransactionRaw{}
		require.NoError(t, proto.Unmarshal(rawBytes, raw))
		require.NoError(t, requireCanonical(raw, rawBytes, "raw_data"), tx.Type)

		if tx.Type != "TransferContract" && tx.Type != "TriggerSmartContract" {
			continue
		}
		supported++
		_, txID, size, err := parseStrictRaw(tx.RawDataHex)
		require.NoError(t, err, tx.Type)
		assert.Equal(t, tx.TxID, txID)
		assert.Equal(t, len(rawBytes), size)
	}
	assert.Equal(t, 5, supported)
}

func TestStrictRawRejectsMemoScriptsAndUnknownFields(t *testing.T) {
	source, destination := mustGenerateWallet(t), mustGenerateWallet(t)
	base := func() *core.TransactionRaw {
		return nativeRaw(t, source.Address, destination.Address, 1_000_000)
	}
	for _, test := range []struct {
		name  string
		raw   func() []byte
		error string
	}{
		{"memo 500 KB", func() []byte { r := base(); r.Data = bytes.Repeat([]byte{'x'}, 500_000); return marshal(t, r) }, "limit is 512"},
		{"short memo", func() []byte { r := base(); r.Data = []byte("hello"); return marshal(t, r) }, "memo"},
		{"scripts", func() []byte { r := base(); r.Scripts = []byte{1}; return marshal(t, r) }, "scripts"},
		{"auths", func() []byte {
			r := base()
			r.Auths = []*core.Authority{{PermissionName: []byte("x")}}
			return marshal(t, r)
		}, "auths"},
		{"permission id", func() []byte { r := base(); r.Contract[0].PermissionId = 2; return marshal(t, r) }, "permission"},
		{"provider", func() []byte { r := base(); r.Contract[0].Provider = []byte{1}; return marshal(t, r) }, "provider"},
		{"two contracts", func() []byte { r := base(); r.Contract = append(r.Contract, r.Contract[0]); return marshal(t, r) }, "exactly one contract"},
		{"unknown raw field", func() []byte {
			return protowire.AppendBytes(protowire.AppendTag(marshal(t, base()), 99, protowire.BytesType), []byte("x"))
		}, "unknown fields"},
		{"unknown nested field", func() []byte {
			r := base()
			value := r.Contract[0].Parameter.Value
			r.Contract[0].Parameter.Value = protowire.AppendVarint(protowire.AppendTag(value, 77, protowire.VarintType), 5)
			return marshal(t, r)
		}, "unknown fields"},
		{"duplicated field", func() []byte {
			// A second expiration is valid protobuf (last value wins) but
			// not canonical, so the signed bytes would differ from what the
			// plugin checked.
			encoded := marshal(t, base())
			return protowire.AppendVarint(protowire.AppendTag(encoded, 8, protowire.VarintType), 1)
		}, "not canonically encoded"},
		{"type_url mismatch", func() []byte {
			r := base()
			r.Contract[0].Parameter.TypeUrl = "type.googleapis.com/protocol.TriggerSmartContract"
			return marshal(t, r)
		}, "type_url"},
		{"unsupported contract", func() []byte {
			r := base()
			r.Contract[0].Type = core.Transaction_Contract_FreezeBalanceV2Contract
			return marshal(t, r)
		}, "unsupported contract type"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, _, _, err := parseStrictRaw(hex.EncodeToString(test.raw()))
			require.Error(t, err)
			assert.Contains(t, err.Error(), test.error)
		})
	}
}

func TestTRC20TransferRejectsNonZeroAddressHighBytes(t *testing.T) {
	now := time.Date(2026, 6, 8, 12, 0, 0, 0, time.UTC)
	source, destination := mustGenerateWallet(t), mustGenerateWallet(t)
	keys := newTestSigningKeys(t)
	auth := makeTestAuthorization(source.Address, destination.Address, 5_000_000, now.Add(10*time.Minute))
	auth.AssetStandard, auth.ContractAddress = AssetStandardTRC20, testTRC20Contract

	valid := makeTRC20UnsignedTx(t, source.Address, testTRC20Contract, destination.Address, 5_000_000, 20_000_000, now.Add(5*time.Minute), false)
	_, _, err := signAuthorizedTest(t, source.PrivateKey, keys, auth, valid, now, auth.VaultKeyID, auth.TenantID)
	require.NoError(t, err)

	// The 0x41 TRON prefix in byte 11 of the ABI word used to be accepted.
	dirty := makeTRC20UnsignedTx(t, source.Address, testTRC20Contract, destination.Address, 5_000_000, 20_000_000, now.Add(5*time.Minute), true)
	_, _, err = signAuthorizedTest(t, source.PrivateKey, keys, auth, dirty, now, auth.VaultKeyID, auth.TenantID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "TRC-20 destination")
}

func TestEstimateCostEnforcesTokenAllowlistAndFeeCaps(t *testing.T) {
	now := time.Date(2026, 6, 8, 12, 0, 0, 0, time.UTC)
	source, destination := mustGenerateWallet(t), mustGenerateWallet(t)
	policy := testTransactionPolicy()
	auth := makeTestAuthorization(source.Address, destination.Address, 5_000_000, now.Add(10*time.Minute))
	auth.AssetStandard, auth.ContractAddress = AssetStandardTRC20, testTRC20Contract

	trc20 := makeTRC20UnsignedTx(t, source.Address, testTRC20Contract, destination.Address, 5_000_000, 20_000_000, now.Add(5*time.Minute), false)
	cost, err := EstimateCost(trc20, auth, policy)
	require.NoError(t, err)
	assert.Greater(t, cost, int64(20_000_000), "fee_limit plus bandwidth")

	foreign := mustGenerateWallet(t).Address
	auth.ContractAddress = foreign
	_, err = EstimateCost(makeTRC20UnsignedTx(t, source.Address, foreign, destination.Address, 5_000_000, 20_000_000, now.Add(5*time.Minute), false), auth, policy)
	require.ErrorContains(t, err, "not allowlisted")
	auth.ContractAddress = testTRC20Contract

	_, err = EstimateCost(makeTRC20UnsignedTx(t, source.Address, testTRC20Contract, destination.Address, 5_000_000, CeilingFeeLimitSun+1, now.Add(5*time.Minute), false), auth, policy)
	require.ErrorContains(t, err, "fee_limit exceeds")

	native := nativeRaw(t, source.Address, destination.Address, 1_000_000)
	native.FeeLimit = 1
	nativeAuth := makeTestAuthorization(source.Address, destination.Address, 1_000_000, now.Add(10*time.Minute))
	_, err = EstimateCost(unsignedFromRaw(t, native), nativeAuth, policy)
	require.ErrorContains(t, err, "must not set fee_limit")

	nativeAuth.Purpose = "native_funding"
	nativeAuth.AmountMinorUnits = NewRawAmountFromInt64(CeilingNativeFundingSun + 1)
	_, err = EstimateCost(unsignedFromRaw(t, nativeRaw(t, source.Address, destination.Address, CeilingNativeFundingSun+1)), nativeAuth, policy)
	require.ErrorContains(t, err, "native_funding amount")

	activation := makeAccountCreateUnsignedTx(t, source.Address, destination.Address, now.Add(5*time.Minute))
	cost, err = EstimateCost(activation, nativeAuth, policy)
	require.NoError(t, err)
	assert.LessOrEqual(t, cost, CeilingActivationCostSun)
	policy.MaxActivationCostSun = 1_000_000
	_, err = EstimateCost(activation, nativeAuth, policy)
	require.ErrorContains(t, err, "activation cost")
}

func TestTransactionPolicyCannotExceedCeilings(t *testing.T) {
	policy := testTransactionPolicy()
	require.NoError(t, policy.Validate())
	for _, mutate := range []func(*TransactionPolicy){
		func(p *TransactionPolicy) { p.MaxFeeLimitSun = CeilingFeeLimitSun + 1 },
		func(p *TransactionPolicy) { p.FeeWindowDaySun = CeilingFeeWindowDaySun + 1 },
		func(p *TransactionPolicy) { p.FeeWindowHourSun = 0 },
		func(p *TransactionPolicy) { p.TRC20Contracts = map[string][]string{"ethereum": {testTRC20Contract}} },
		func(p *TransactionPolicy) { p.TRC20Contracts = map[string][]string{"tron_mainnet": {"not-an-address"}} },
	} {
		changed := testTransactionPolicy()
		mutate(&changed)
		require.Error(t, changed.Validate())
	}
}

const testTRC20Contract = "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t"

func testTransactionPolicy() TransactionPolicy {
	return TransactionPolicy{
		TRC20Contracts: map[string][]string{"tron_mainnet": {testTRC20Contract}},
		MaxFeeLimitSun: CeilingFeeLimitSun, MaxActivationCostSun: CeilingActivationCostSun, MaxNativeFundingSun: CeilingNativeFundingSun,
		FeeWindowHourSun: CeilingFeeWindowHourSun, FeeWindowDaySun: CeilingFeeWindowDaySun,
	}
}

func nativeRaw(t *testing.T, source, destination string, amount int64) *core.TransactionRaw {
	t.Helper()
	sourceAddress, err := address.Base58ToAddress(source)
	require.NoError(t, err)
	destinationAddress, err := address.Base58ToAddress(destination)
	require.NoError(t, err)
	value := marshal(t, &core.TransferContract{OwnerAddress: sourceAddress.Bytes(), ToAddress: destinationAddress.Bytes(), Amount: amount})
	expires := time.Date(2026, 6, 8, 12, 5, 0, 0, time.UTC)
	return &core.TransactionRaw{
		RefBlockBytes: []byte{0x00, 0x01}, RefBlockHash: []byte{2, 3, 4, 5, 6, 7, 8, 9},
		Expiration: expires.UnixMilli(), Timestamp: expires.Add(-5 * time.Minute).UnixMilli(),
		Contract: []*core.Transaction_Contract{{Type: core.Transaction_Contract_TransferContract,
			Parameter: &anypb.Any{TypeUrl: "type.googleapis.com/protocol.TransferContract", Value: value}}},
	}
}

func makeTRC20UnsignedTx(t *testing.T, source, contract, destination string, amount, feeLimit int64, expiresAt time.Time, prefixedAddress bool) UnsignedTransaction {
	t.Helper()
	sourceAddress, err := address.Base58ToAddress(source)
	require.NoError(t, err)
	contractAddress, err := address.Base58ToAddress(contract)
	require.NoError(t, err)
	destinationAddress, err := address.Base58ToAddress(destination)
	require.NoError(t, err)
	selector, err := hex.DecodeString(TransferSelector)
	require.NoError(t, err)
	addressWord := make([]byte, 32)
	if prefixedAddress {
		copy(addressWord[11:], destinationAddress.Bytes())
	} else {
		copy(addressWord[12:], destinationAddress.Bytes()[1:])
	}
	amountWord := make([]byte, 32)
	big.NewInt(amount).FillBytes(amountWord)
	data := append(append(selector, addressWord...), amountWord...)
	value := marshal(t, &core.TriggerSmartContract{OwnerAddress: sourceAddress.Bytes(), ContractAddress: contractAddress.Bytes(), Data: data})
	raw := &core.TransactionRaw{
		RefBlockBytes: []byte{0x00, 0x01}, RefBlockHash: []byte{2, 3, 4, 5, 6, 7, 8, 9},
		Expiration: expiresAt.UnixMilli(), Timestamp: expiresAt.Add(-5 * time.Minute).UnixMilli(), FeeLimit: feeLimit,
		Contract: []*core.Transaction_Contract{{Type: core.Transaction_Contract_TriggerSmartContract,
			Parameter: &anypb.Any{TypeUrl: "type.googleapis.com/protocol.TriggerSmartContract", Value: value}}},
	}
	return unsignedFromRaw(t, raw)
}

func unsignedFromRaw(t *testing.T, raw *core.TransactionRaw) UnsignedTransaction {
	t.Helper()
	rawBytes := marshal(t, raw)
	sum := sha256.Sum256(rawBytes)
	return UnsignedTransaction{TxID: hex.EncodeToString(sum[:]), RawDataHex: hex.EncodeToString(rawBytes), RawData: json.RawMessage(`{}`), Visible: true}
}

func marshal(t *testing.T, message proto.Message) []byte {
	t.Helper()
	encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(message)
	require.NoError(t, err)
	return encoded
}
