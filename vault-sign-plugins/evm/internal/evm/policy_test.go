package evm

import (
	"testing"

	gethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

func testPolicy() TransactionPolicy {
	return TransactionPolicy{
		Chains:            map[string]ChainPolicy{testChainID: {NetworkCode: "ETHEREUM-SEPOLIA", ERC20Contracts: []string{testERC20Contract}}},
		MaxPriorityFeeWei: CeilingMaxPriorityFeeWei, MaxFeePerGasWei: CeilingMaxFeePerGasWei,
		MaxGasLimitERC20: CeilingGasLimitERC20, MaxGasLimitNative: CeilingGasLimitNative, MaxTxFeeWei: CeilingTxFeeWei,
		FeeWindowHourWei: CeilingFeeWindowHourWei, FeeWindowDayWei: CeilingFeeWindowDayWei,
	}
}

func TestCheckTransactionEnforcesChainTokenAndFeeCaps(t *testing.T) {
	native := SigningAuthorization{NetworkIdentifier: testChainID, NetworkCode: "ETHEREUM-SEPOLIA", AssetStandard: AssetStandardNative}
	erc20 := native
	erc20.AssetStandard, erc20.ContractAddress = AssetStandardERC20, testERC20Contract
	tx := func(gas uint64, tip, feeCap string) UnsignedTransaction {
		return UnsignedTransaction{ChainID: testChainID, Nonce: "1", MaxPriorityFeePerGasWei: tip, MaxFeePerGasWei: feeCap, GasLimit: gas, AccessList: gethtypes.AccessList{}}
	}

	fee, err := CheckTransaction(tx(21_000, "1000000000", "3000000000"), native, testPolicy())
	require.NoError(t, err)
	require.Equal(t, int64(21_000*3_000_000_000), fee)
	_, err = CheckTransaction(tx(100_000, "20000000000", "200000000000"), erc20, testPolicy())
	require.NoError(t, err, "the ceiling itself is allowed")

	foreign := erc20
	foreign.ContractAddress = "0x1111111111111111111111111111111111111111"
	cheaper := testPolicy()
	cheaper.MaxTxFeeWei = 1_000_000_000_000_000
	otherChain := native
	otherChain.NetworkIdentifier = "1"
	wrongCode := native
	wrongCode.NetworkCode = "ETHEREUM-MAINNET"
	for _, test := range []struct {
		name   string
		tx     UnsignedTransaction
		auth   SigningAuthorization
		policy TransactionPolicy
		error  string
	}{
		{"foreign ERC-20", tx(60_000, "1", "2"), foreign, testPolicy(), "not allowlisted"},
		{"tip over cap", tx(21_000, "20000000001", "30000000000"), native, testPolicy(), "maxPriorityFeePerGas"},
		{"fee cap over cap", tx(21_000, "1", "200000000001"), native, testPolicy(), "maxFeePerGas"},
		{"native gas over 21000", tx(21_001, "1", "2"), native, testPolicy(), "gasLimit"},
		{"ERC-20 gas over 100000", tx(100_001, "1", "2"), erc20, testPolicy(), "gasLimit"},
		{"transaction fee over tenant cap", tx(100_000, "1", "20000000000"), erc20, cheaper, "transaction fee"},
		{"chain not allowlisted", tx(21_000, "1", "2"), otherChain, testPolicy(), "chain ID"},
		{"network code mismatch", tx(21_000, "1", "2"), wrongCode, testPolicy(), "network code"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := CheckTransaction(test.tx, test.auth, test.policy)
			require.ErrorContains(t, err, test.error)
		})
	}
}

func TestTransactionPolicyCannotExceedCeilings(t *testing.T) {
	policy := testPolicy()
	require.NoError(t, policy.Validate())
	for _, mutate := range []func(*TransactionPolicy){
		func(p *TransactionPolicy) { p.MaxPriorityFeeWei = CeilingMaxPriorityFeeWei + 1 },
		func(p *TransactionPolicy) { p.MaxGasLimitNative = CeilingGasLimitNative + 1 },
		func(p *TransactionPolicy) { p.FeeWindowDayWei = CeilingFeeWindowDayWei + 1 },
		func(p *TransactionPolicy) { p.Chains = nil },
		func(p *TransactionPolicy) { p.Chains = map[string]ChainPolicy{"01": {NetworkCode: "X"}} },
		func(p *TransactionPolicy) {
			p.Chains = map[string]ChainPolicy{"1": {NetworkCode: "X"}, "2": {NetworkCode: "X"}}
		},
		func(p *TransactionPolicy) {
			p.Chains = map[string]ChainPolicy{"1": {NetworkCode: "X", ERC20Contracts: []string{"bogus"}}}
		},
	} {
		changed := testPolicy()
		mutate(&changed)
		require.Error(t, changed.Validate())
	}
}
