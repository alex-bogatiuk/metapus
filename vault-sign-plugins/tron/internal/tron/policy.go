package tron

import (
	"fmt"
	"slices"

	"github.com/fbsobreira/gotron-sdk/pkg/address"
	"github.com/fbsobreira/gotron-sdk/pkg/proto/core"
	"google.golang.org/protobuf/proto"
)

// Ceilings from P001 (I7). A tenant transaction policy may tighten them but
// never exceed them, so a plugin operator cannot raise the fee budget.
const (
	CeilingFeeLimitSun       int64 = 50_000_000    // 50 TRX per TRC-20 transaction
	CeilingActivationCostSun int64 = 2_000_000     // 2 TRX per activation
	CeilingNativeFundingSun  int64 = 100_000_000   // 100 TRX per native_funding
	CeilingFeeWindowHourSun  int64 = 500_000_000   // 500 TRX per hour
	CeilingFeeWindowDaySun   int64 = 3_000_000_000 // 3 000 TRX per 24 hours

	// bandwidthPriceSun is the burn price of one bandwidth byte when the
	// account has no free bandwidth left.
	bandwidthPriceSun int64 = 1_000
	// signedOverheadBytes covers what TRON charges beyond raw_data: the
	// transaction envelope, one 65-byte signature and the 64-byte result
	// reserve (MAX_RESULT_SIZE_IN_TX).
	signedOverheadBytes int64 = 134
	// accountCreationSun is the system fee TRON burns when a TRX transfer or
	// AccountCreateContract creates a new account, including the extra
	// bandwidth fee for a new account.
	accountCreationSun int64 = 1_100_000
)

// TransactionPolicy is the per-tenant fee and token policy. Until the signed
// policy bundle (P001 S2) exists it lives in plugin configuration.
type TransactionPolicy struct {
	TRC20Contracts       map[string][]string `json:"trc20_contracts"`
	MaxFeeLimitSun       int64               `json:"max_fee_limit_sun"`
	MaxActivationCostSun int64               `json:"max_activation_cost_sun"`
	MaxNativeFundingSun  int64               `json:"max_native_funding_sun"`
	FeeWindowHourSun     int64               `json:"fee_window_hour_sun"`
	FeeWindowDaySun      int64               `json:"fee_window_day_sun"`
}

// Validate checks that every limit is positive and within the P001 ceiling,
// and that token contracts are valid TRON addresses on supported networks.
func (p TransactionPolicy) Validate() error {
	limits := []struct {
		name           string
		value, ceiling int64
	}{
		{"max_fee_limit_sun", p.MaxFeeLimitSun, CeilingFeeLimitSun},
		{"max_activation_cost_sun", p.MaxActivationCostSun, CeilingActivationCostSun},
		{"max_native_funding_sun", p.MaxNativeFundingSun, CeilingNativeFundingSun},
		{"fee_window_hour_sun", p.FeeWindowHourSun, CeilingFeeWindowHourSun},
		{"fee_window_day_sun", p.FeeWindowDaySun, CeilingFeeWindowDaySun},
	}
	for _, limit := range limits {
		if limit.value <= 0 || limit.value > limit.ceiling {
			return fmt.Errorf("%s must be in 1..%d", limit.name, limit.ceiling)
		}
	}
	if p.FeeWindowHourSun > p.FeeWindowDaySun {
		return fmt.Errorf("fee_window_hour_sun must not exceed fee_window_day_sun")
	}
	for network, contracts := range p.TRC20Contracts {
		if network != "tron_nile" && network != "tron_mainnet" {
			return fmt.Errorf("unsupported network: %s", network)
		}
		seen := map[string]bool{}
		for _, contract := range contracts {
			if !ValidateAddress(contract) || seen[contract] {
				return fmt.Errorf("invalid or duplicate TRC-20 contract on %s", network)
			}
			seen[contract] = true
		}
	}
	return nil
}

// EstimateCost parses the transaction strictly, checks it against the tenant
// transaction policy and returns an upper estimate of the TRX it can burn or
// spend on fees. The estimate goes into the tenant fee window.
func EstimateCost(unsigned UnsignedTransaction, auth SigningAuthorization, policy TransactionPolicy) (int64, error) {
	raw, _, size, err := parseStrictRaw(unsigned.RawDataHex)
	if err != nil {
		return 0, err
	}
	bandwidth := (int64(size) + signedOverheadBytes) * bandwidthPriceSun
	contract := raw.GetContract()[0]
	switch contract.GetType() {
	case core.Transaction_Contract_TriggerSmartContract:
		if raw.GetFeeLimit() <= 0 || raw.GetFeeLimit() > policy.MaxFeeLimitSun {
			return 0, fmt.Errorf("fee_limit exceeds tenant policy")
		}
		var trigger core.TriggerSmartContract
		if err := proto.Unmarshal(contract.GetParameter().GetValue(), &trigger); err != nil {
			return 0, fmt.Errorf("unmarshal TriggerSmartContract: %w", err)
		}
		token := address.Address(trigger.GetContractAddress()).String()
		if !slices.Contains(policy.TRC20Contracts[PluginNetwork(auth)], token) {
			return 0, fmt.Errorf("TRC-20 contract is not allowlisted")
		}
		return raw.GetFeeLimit() + bandwidth, nil
	case core.Transaction_Contract_TransferContract:
		if raw.GetFeeLimit() != 0 {
			return 0, fmt.Errorf("native transfer must not set fee_limit")
		}
		if auth.Purpose == "native_funding" {
			amount, err := auth.AmountMinorUnits.Int64Exact()
			if err != nil || amount > policy.MaxNativeFundingSun {
				return 0, fmt.Errorf("native_funding amount exceeds tenant policy")
			}
		}
		return bandwidth + accountCreationSun, nil
	case core.Transaction_Contract_AccountCreateContract:
		if raw.GetFeeLimit() != 0 {
			return 0, fmt.Errorf("activation must not set fee_limit")
		}
		cost := bandwidth + accountCreationSun
		if cost > policy.MaxActivationCostSun {
			return 0, fmt.Errorf("activation cost exceeds tenant policy")
		}
		return cost, nil
	default:
		return 0, fmt.Errorf("unsupported contract type: %s", contract.GetType())
	}
}
