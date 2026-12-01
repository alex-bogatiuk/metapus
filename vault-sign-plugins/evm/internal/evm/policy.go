package evm

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
)

// Ceilings from P001 (I7). A tenant transaction policy may tighten them but
// never exceed them, so a plugin operator cannot raise the fee budget. The
// fee window is one budget across all chain IDs in native wei.
const (
	CeilingMaxPriorityFeeWei int64 = 20_000_000_000            // 20 gwei
	CeilingMaxFeePerGasWei   int64 = 200_000_000_000           // 200 gwei
	CeilingGasLimitERC20     int64 = 100_000                   // ERC-20 transfer
	CeilingGasLimitNative    int64 = 21_000                    // native transfer to an EOA
	CeilingTxFeeWei          int64 = 20_000_000_000_000_000    // 0.02 ETH per transaction
	CeilingFeeWindowHourWei  int64 = 150_000_000_000_000_000   // 0.15 ETH per hour
	CeilingFeeWindowDayWei   int64 = 1_000_000_000_000_000_000 // 1 ETH per 24 hours
)

// ChainPolicy describes one allowlisted chain: the Metapus network code the
// authorization must carry and the ERC-20 contracts that may be transferred.
type ChainPolicy struct {
	NetworkCode    string   `json:"network_code"`
	ERC20Contracts []string `json:"erc20_contracts"`
	// Testnet exempts the chain from mandatory merchant custody (P001 I10).
	// Every other chain is treated as mainnet.
	Testnet bool `json:"testnet,omitempty"`
}

// TransactionPolicy is the per-tenant chain, token and fee policy. Until the
// signed policy bundle (P001 S2) exists it lives in plugin configuration.
type TransactionPolicy struct {
	Chains            map[string]ChainPolicy `json:"chains"`
	MaxPriorityFeeWei int64                  `json:"max_priority_fee_wei"`
	MaxFeePerGasWei   int64                  `json:"max_fee_per_gas_wei"`
	MaxGasLimitERC20  int64                  `json:"max_gas_limit_erc20"`
	MaxGasLimitNative int64                  `json:"max_gas_limit_native"`
	MaxTxFeeWei       int64                  `json:"max_tx_fee_wei"`
	FeeWindowHourWei  int64                  `json:"fee_window_hour_wei"`
	FeeWindowDayWei   int64                  `json:"fee_window_day_wei"`
}

// CanonicalChainID reports whether s is a positive decimal chain ID without
// leading zeros or sign.
func CanonicalChainID(s string) bool {
	value, err := strconv.ParseUint(s, 10, 64)
	return err == nil && value > 0 && strconv.FormatUint(value, 10) == s
}

// Validate checks limits against the P001 ceilings and normalizes contract
// addresses to their checksummed form.
func (p *TransactionPolicy) Validate() error {
	limits := []struct {
		name           string
		value, ceiling int64
	}{
		{"max_priority_fee_wei", p.MaxPriorityFeeWei, CeilingMaxPriorityFeeWei},
		{"max_fee_per_gas_wei", p.MaxFeePerGasWei, CeilingMaxFeePerGasWei},
		{"max_gas_limit_erc20", p.MaxGasLimitERC20, CeilingGasLimitERC20},
		{"max_gas_limit_native", p.MaxGasLimitNative, CeilingGasLimitNative},
		{"max_tx_fee_wei", p.MaxTxFeeWei, CeilingTxFeeWei},
		{"fee_window_hour_wei", p.FeeWindowHourWei, CeilingFeeWindowHourWei},
		{"fee_window_day_wei", p.FeeWindowDayWei, CeilingFeeWindowDayWei},
	}
	for _, limit := range limits {
		if limit.value <= 0 || limit.value > limit.ceiling {
			return fmt.Errorf("%s must be in 1..%d", limit.name, limit.ceiling)
		}
	}
	if p.MaxPriorityFeeWei > p.MaxFeePerGasWei || p.FeeWindowHourWei > p.FeeWindowDayWei {
		return fmt.Errorf("priority fee and hourly window must not exceed fee cap and daily window")
	}
	if len(p.Chains) == 0 {
		return fmt.Errorf("at least one chain is required")
	}
	codes := map[string]bool{}
	for chainID, chain := range p.Chains {
		if !CanonicalChainID(chainID) || chain.NetworkCode == "" || codes[chain.NetworkCode] {
			return fmt.Errorf("invalid chain %q or duplicate network code", chainID)
		}
		codes[chain.NetworkCode] = true
		seen := map[string]bool{}
		for i, contract := range chain.ERC20Contracts {
			normalized, err := NormalizeAddress(contract)
			if err != nil || seen[normalized] {
				return fmt.Errorf("invalid or duplicate ERC-20 contract on chain %s", chainID)
			}
			seen[normalized] = true
			chain.ERC20Contracts[i] = normalized
		}
		slices.Sort(chain.ERC20Contracts)
	}
	return nil
}

// CheckTransaction validates the chain, network code, token and fee fields
// of an EIP-1559 envelope against the policy and returns the maximum fee in
// wei the transaction can spend (gasLimit × maxFeePerGas).
func CheckTransaction(unsigned UnsignedTransaction, auth SigningAuthorization, policy TransactionPolicy) (int64, error) {
	chain, ok := policy.Chains[auth.NetworkIdentifier]
	if !ok || unsigned.ChainID != auth.NetworkIdentifier {
		return 0, fmt.Errorf("chain ID is not allowlisted")
	}
	if auth.NetworkCode != chain.NetworkCode {
		return 0, fmt.Errorf("network code does not match allowlisted chain")
	}
	var gasCeiling int64
	switch auth.AssetStandard {
	case AssetStandardNative:
		gasCeiling = policy.MaxGasLimitNative
	case AssetStandardERC20:
		if !slices.Contains(chain.ERC20Contracts, auth.ContractAddress) {
			return 0, fmt.Errorf("ERC-20 contract is not allowlisted")
		}
		gasCeiling = policy.MaxGasLimitERC20
	default:
		return 0, fmt.Errorf("unsupported asset_standard: %s", auth.AssetStandard)
	}
	tip, tipOK := new(big.Int).SetString(unsigned.MaxPriorityFeePerGasWei, 10)
	feeCap, feeOK := new(big.Int).SetString(unsigned.MaxFeePerGasWei, 10)
	if !tipOK || !feeOK || tip.Sign() <= 0 || feeCap.Sign() <= 0 {
		return 0, fmt.Errorf("invalid fee fields")
	}
	if tip.Cmp(big.NewInt(policy.MaxPriorityFeeWei)) > 0 {
		return 0, fmt.Errorf("maxPriorityFeePerGas exceeds tenant policy")
	}
	if feeCap.Cmp(big.NewInt(policy.MaxFeePerGasWei)) > 0 {
		return 0, fmt.Errorf("maxFeePerGas exceeds tenant policy")
	}
	if unsigned.GasLimit == 0 || unsigned.GasLimit > uint64(gasCeiling) {
		return 0, fmt.Errorf("gasLimit exceeds tenant policy")
	}
	// gasLimit ≤ 100 000 and feeCap ≤ 200 gwei keep the product far below
	// the int64 range.
	maxFee := new(big.Int).Mul(new(big.Int).SetUint64(unsigned.GasLimit), feeCap)
	if maxFee.Cmp(big.NewInt(policy.MaxTxFeeWei)) > 0 {
		return 0, fmt.Errorf("transaction fee exceeds tenant policy")
	}
	return maxFee.Int64(), nil
}
