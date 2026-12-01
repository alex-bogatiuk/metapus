package backend

import (
	"context"
	"fmt"
	"strings"
	"time"
	"vault-plugin-secrets-evm/internal/evm"
	"vault-plugin-secrets-evm/internal/json"

	"github.com/hashicorp/vault/sdk/framework"
	"github.com/hashicorp/vault/sdk/logical"
)

const transactionPolicySchemaV1 = "evm_transaction_policy.v1"

// transactionPolicyConfig holds the chain and ERC-20 allowlist and fee limits
// until the offline-signed policy bundle (P001 S2) takes them over. Signing
// fails closed while it is absent.
type transactionPolicyConfig struct {
	SchemaVersion string `json:"schema_version"`
	Revision      int    `json:"revision"`
	evm.TransactionPolicy
}

func pathTransactionPolicy(b *evmBackend) []*framework.Path {
	return []*framework.Path{{
		Pattern: "tenants/" + framework.GenericNameRegex("tenant_id") + "/config/transaction-policy",
		Fields: map[string]*framework.FieldSchema{
			"tenant_id":            {Type: framework.TypeString},
			"schema_version":       {Type: framework.TypeString, Required: true},
			"revision":             {Type: framework.TypeInt, Required: true, Description: "Must be the stored revision plus one"},
			"chains":               {Type: framework.TypeMap, Required: true, Description: "Chain ID to {network_code, erc20_contracts}"},
			"max_priority_fee_wei": {Type: framework.TypeInt64, Description: "Default and ceiling 20 gwei"},
			"max_fee_per_gas_wei":  {Type: framework.TypeInt64, Description: "Default and ceiling 200 gwei"},
			"max_gas_limit_erc20":  {Type: framework.TypeInt64, Description: "Default and ceiling 100 000"},
			"max_gas_limit_native": {Type: framework.TypeInt64, Description: "Default and ceiling 21 000"},
			"max_tx_fee_wei":       {Type: framework.TypeInt64, Description: "Default and ceiling 0.02 ETH"},
			"fee_window_hour_wei":  {Type: framework.TypeInt64, Description: "Default and ceiling 0.15 ETH, all chains together"},
			"fee_window_day_wei":   {Type: framework.TypeInt64, Description: "Default and ceiling 1 ETH, all chains together"},
		},
		Operations: map[logical.Operation]framework.OperationHandler{
			logical.UpdateOperation: &framework.PathOperation{Callback: b.pathTransactionPolicyWrite},
			logical.ReadOperation:   &framework.PathOperation{Callback: b.pathTransactionPolicyRead},
		},
		HelpSynopsis: "Configures the tenant chain and ERC-20 allowlist and fee limits; operator only",
	}}
}

func transactionPolicyConfigKey(tenantID string) string {
	return tenantStorageKey(tenantID, "config", "transaction-policy")
}

func (b *evmBackend) pathTransactionPolicyWrite(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	tenantID := strings.TrimSpace(data.Get("tenant_id").(string))
	if !tenantIDPattern.MatchString(tenantID) {
		return logical.ErrorResponse("tenant_id must be a canonical UUID"), nil
	}
	if data.Get("schema_version").(string) != transactionPolicySchemaV1 {
		return logical.ErrorResponse("schema_version must be %s", transactionPolicySchemaV1), nil
	}
	var chains map[string]evm.ChainPolicy
	encoded, err := json.Marshal(data.Get("chains"))
	if err != nil || json.Unmarshal(encoded, &chains) != nil {
		return logical.ErrorResponse("chains must map chain IDs to {network_code, erc20_contracts}"), nil
	}
	limit := func(field string, ceiling int64) int64 {
		if value := data.Get(field).(int64); value != 0 {
			return value
		}
		return ceiling
	}
	cfg := transactionPolicyConfig{SchemaVersion: transactionPolicySchemaV1, Revision: data.Get("revision").(int), TransactionPolicy: evm.TransactionPolicy{
		Chains:            chains,
		MaxPriorityFeeWei: limit("max_priority_fee_wei", evm.CeilingMaxPriorityFeeWei),
		MaxFeePerGasWei:   limit("max_fee_per_gas_wei", evm.CeilingMaxFeePerGasWei),
		MaxGasLimitERC20:  limit("max_gas_limit_erc20", evm.CeilingGasLimitERC20),
		MaxGasLimitNative: limit("max_gas_limit_native", evm.CeilingGasLimitNative),
		MaxTxFeeWei:       limit("max_tx_fee_wei", evm.CeilingTxFeeWei),
		FeeWindowHourWei:  limit("fee_window_hour_wei", evm.CeilingFeeWindowHourWei),
		FeeWindowDayWei:   limit("fee_window_day_wei", evm.CeilingFeeWindowDayWei),
	}}
	if err := cfg.Validate(); err != nil {
		return logical.ErrorResponse("invalid transaction policy: %v", err), nil
	}
	authorization, err := b.getAuthorizationConfig(ctx, req.Storage, tenantID)
	if err != nil || authorization.SchemaVersion != tenantSigningConfigSchemaV1 {
		return logical.ErrorResponse("tenant signing configuration is unavailable"), nil
	}
	for chainID := range cfg.Chains {
		if !authorization.allowsChain(chainID) {
			return logical.ErrorResponse("chain %s is not in allowed_chain_ids", chainID), nil
		}
	}
	b.signMu.Lock()
	defer b.signMu.Unlock()
	if state, err := b.getPolicyBundleState(ctx, req.Storage, tenantID); err != nil {
		return logical.ErrorResponse("policy bundle state unavailable"), nil
	} else if state.locked() {
		return logical.ErrorResponse("transaction policy is managed by the policy bundle and cannot be written"), nil
	}
	old, err := b.getTransactionPolicy(ctx, req.Storage, tenantID)
	if err != nil {
		return logical.ErrorResponse("transaction policy unavailable"), nil
	}
	if cfg.Revision != old.Revision+1 {
		return logical.ErrorResponse("transaction policy revision must increase by one"), nil
	}
	payload, err := json.Marshal(cfg)
	if err != nil {
		return logical.ErrorResponse("internal error"), nil
	}
	if err := req.Storage.Put(ctx, &logical.StorageEntry{Key: transactionPolicyConfigKey(tenantID), Value: payload, SealWrap: true}); err != nil {
		return logical.ErrorResponse("failed to save transaction policy"), nil
	}
	b.Logger().Warn("tenant transaction policy changed", "tenant_id", tenantID, "revision", cfg.Revision)
	return transactionPolicyResponse(cfg), nil
}

func (b *evmBackend) pathTransactionPolicyRead(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	cfg, err := b.getTransactionPolicy(ctx, req.Storage, data.Get("tenant_id").(string))
	if err != nil {
		return logical.ErrorResponse("transaction policy unavailable"), nil
	}
	if cfg.SchemaVersion != transactionPolicySchemaV1 {
		return logical.ErrorResponse("transaction policy is not configured"), nil
	}
	return transactionPolicyResponse(cfg), nil
}

func transactionPolicyResponse(cfg transactionPolicyConfig) *logical.Response {
	return &logical.Response{Data: map[string]any{
		"schema_version": cfg.SchemaVersion, "revision": cfg.Revision, "chains": cfg.Chains,
		"max_priority_fee_wei": cfg.MaxPriorityFeeWei, "max_fee_per_gas_wei": cfg.MaxFeePerGasWei,
		"max_gas_limit_erc20": cfg.MaxGasLimitERC20, "max_gas_limit_native": cfg.MaxGasLimitNative,
		"max_tx_fee_wei":      cfg.MaxTxFeeWei,
		"fee_window_hour_wei": cfg.FeeWindowHourWei, "fee_window_day_wei": cfg.FeeWindowDayWei,
	}}
}

func (b *evmBackend) getTransactionPolicy(ctx context.Context, storage logical.Storage, tenantID string) (transactionPolicyConfig, error) {
	var cfg transactionPolicyConfig
	entry, err := storage.Get(ctx, transactionPolicyConfigKey(tenantID))
	if err != nil || entry == nil {
		return cfg, err
	}
	if err := json.Unmarshal(entry.Value, &cfg); err != nil {
		return cfg, err
	}
	if cfg.SchemaVersion != transactionPolicySchemaV1 || cfg.Revision <= 0 {
		return cfg, fmt.Errorf("invalid transaction policy")
	}
	return cfg, cfg.Validate()
}

// feeWindow is the tenant's record of maximum fees for signed transactions
// over the last 24 hours, one entry per minute, across all chain IDs. It is
// read and written under signMu.
type feeWindow struct {
	Entries []feeWindowEntry `json:"entries"`
}

type feeWindowEntry struct {
	At     int64 `json:"at"`
	FeeWei int64 `json:"fee_wei"`
}

func feeWindowKey(tenantID string) string {
	return tenantStorageKey(tenantID, "fee-window")
}

// reserveFee checks that adding fee keeps both windows within the policy and
// records it before the signature is returned, so a failed later step can
// only over-count.
func reserveFee(ctx context.Context, storage logical.Storage, tenantID string, policy evm.TransactionPolicy, fee int64, now time.Time) error {
	if fee == 0 {
		return nil
	}
	var window feeWindow
	entry, err := storage.Get(ctx, feeWindowKey(tenantID))
	if err != nil {
		return fmt.Errorf("read fee window")
	}
	if entry != nil {
		if err := json.Unmarshal(entry.Value, &window); err != nil {
			return fmt.Errorf("fee window is corrupted")
		}
	}
	dayStart, hourStart := now.Add(-24*time.Hour).Unix(), now.Add(-time.Hour).Unix()
	kept := window.Entries[:0]
	var day, hour int64
	for _, item := range window.Entries {
		if item.At <= dayStart {
			continue
		}
		kept = append(kept, item)
		day += item.FeeWei
		if item.At > hourStart {
			hour += item.FeeWei
		}
	}
	if hour+fee > policy.FeeWindowHourWei {
		return fmt.Errorf("tenant hourly fee window exhausted")
	}
	if day+fee > policy.FeeWindowDayWei {
		return fmt.Errorf("tenant daily fee window exhausted")
	}
	minute := now.Unix() - now.Unix()%60
	if n := len(kept); n > 0 && kept[n-1].At == minute {
		kept[n-1].FeeWei += fee
	} else {
		kept = append(kept, feeWindowEntry{At: minute, FeeWei: fee})
	}
	window.Entries = kept
	payload, err := json.Marshal(window)
	if err != nil {
		return err
	}
	return storage.Put(ctx, &logical.StorageEntry{Key: feeWindowKey(tenantID), Value: payload, SealWrap: true})
}
