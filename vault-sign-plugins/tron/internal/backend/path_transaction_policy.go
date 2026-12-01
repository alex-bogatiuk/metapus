package backend

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"vault-plugin-secrets-tron/internal/json"
	"vault-plugin-secrets-tron/internal/tron"

	"github.com/hashicorp/vault/sdk/framework"
	"github.com/hashicorp/vault/sdk/logical"
)

const transactionPolicySchemaV1 = "tron_transaction_policy.v1"

// transactionPolicyConfig holds the TRC-20 allowlist and fee limits until
// the offline-signed policy bundle (P001 S2) takes them over. Signing fails
// closed while it is absent.
type transactionPolicyConfig struct {
	SchemaVersion string `json:"schema_version"`
	Revision      int    `json:"revision"`
	tron.TransactionPolicy
}

func pathTransactionPolicy(b *tronBackend) []*framework.Path {
	return []*framework.Path{{
		Pattern: "tenants/" + framework.GenericNameRegex("tenant_id") + "/config/transaction-policy",
		Fields: map[string]*framework.FieldSchema{
			"tenant_id":               {Type: framework.TypeString},
			"schema_version":          {Type: framework.TypeString, Required: true},
			"revision":                {Type: framework.TypeInt, Required: true, Description: "Must be the stored revision plus one"},
			"trc20_contracts":         {Type: framework.TypeMap, Required: true, Description: "Network code to allowlisted TRC-20 contract addresses"},
			"max_fee_limit_sun":       {Type: framework.TypeInt64, Description: "Per-transaction TRC-20 fee_limit; default and ceiling 50 TRX"},
			"max_activation_cost_sun": {Type: framework.TypeInt64, Description: "Per-activation cost; default and ceiling 2 TRX"},
			"max_native_funding_sun":  {Type: framework.TypeInt64, Description: "Per native_funding amount; default and ceiling 100 TRX"},
			"fee_window_hour_sun":     {Type: framework.TypeInt64, Description: "Tenant fee budget per hour; default and ceiling 500 TRX"},
			"fee_window_day_sun":      {Type: framework.TypeInt64, Description: "Tenant fee budget per 24 hours; default and ceiling 3 000 TRX"},
		},
		Operations: map[logical.Operation]framework.OperationHandler{
			logical.UpdateOperation: &framework.PathOperation{Callback: b.pathTransactionPolicyWrite},
			logical.ReadOperation:   &framework.PathOperation{Callback: b.pathTransactionPolicyRead},
		},
		HelpSynopsis: "Configures the tenant TRC-20 allowlist and fee limits; operator only",
	}}
}

func transactionPolicyConfigKey(tenantID string) string {
	return tenantStorageKey(tenantID, "config", "transaction-policy")
}

func (b *tronBackend) pathTransactionPolicyWrite(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	tenantID := strings.TrimSpace(data.Get("tenant_id").(string))
	if !tenantIDPattern.MatchString(tenantID) {
		return logical.ErrorResponse("tenant_id must be a canonical UUID"), nil
	}
	if data.Get("schema_version").(string) != transactionPolicySchemaV1 {
		return logical.ErrorResponse("schema_version must be %s", transactionPolicySchemaV1), nil
	}
	contracts, err := decodeDestinationMap(data.Get("trc20_contracts"))
	if err != nil {
		return logical.ErrorResponse("trc20_contracts must map network codes to address lists"), nil
	}
	for network := range contracts {
		slices.Sort(contracts[network])
	}
	limit := func(field string, ceiling int64) int64 {
		if value := data.Get(field).(int64); value != 0 {
			return value
		}
		return ceiling
	}
	cfg := transactionPolicyConfig{SchemaVersion: transactionPolicySchemaV1, Revision: data.Get("revision").(int), TransactionPolicy: tron.TransactionPolicy{
		TRC20Contracts:       contracts,
		MaxFeeLimitSun:       limit("max_fee_limit_sun", tron.CeilingFeeLimitSun),
		MaxActivationCostSun: limit("max_activation_cost_sun", tron.CeilingActivationCostSun),
		MaxNativeFundingSun:  limit("max_native_funding_sun", tron.CeilingNativeFundingSun),
		FeeWindowHourSun:     limit("fee_window_hour_sun", tron.CeilingFeeWindowHourSun),
		FeeWindowDaySun:      limit("fee_window_day_sun", tron.CeilingFeeWindowDaySun),
	}}
	if err := cfg.Validate(); err != nil {
		return logical.ErrorResponse("invalid transaction policy: %v", err), nil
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

func (b *tronBackend) pathTransactionPolicyRead(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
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
		"schema_version": cfg.SchemaVersion, "revision": cfg.Revision, "trc20_contracts": cfg.TRC20Contracts,
		"max_fee_limit_sun": cfg.MaxFeeLimitSun, "max_activation_cost_sun": cfg.MaxActivationCostSun,
		"max_native_funding_sun": cfg.MaxNativeFundingSun,
		"fee_window_hour_sun":    cfg.FeeWindowHourSun, "fee_window_day_sun": cfg.FeeWindowDaySun,
	}}
}

func (b *tronBackend) getTransactionPolicy(ctx context.Context, storage logical.Storage, tenantID string) (transactionPolicyConfig, error) {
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

// feeWindow is the tenant's record of upper fee estimates for signed
// transactions over the last 24 hours. It is read and written under signMu.
type feeWindow struct {
	Entries []feeWindowEntry `json:"entries"`
}

type feeWindowEntry struct {
	At      int64 `json:"at"`
	CostSun int64 `json:"cost_sun"`
}

func feeWindowKey(tenantID string) string {
	return tenantStorageKey(tenantID, "fee-window")
}

// reserveFee checks that adding cost keeps both windows within the policy and
// records it. Recording happens before the signature is returned, so a failed
// later step can only over-count, never let a signature escape the window.
func reserveFee(ctx context.Context, storage logical.Storage, tenantID string, policy tron.TransactionPolicy, cost int64, now time.Time) error {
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
		day += item.CostSun
		if item.At > hourStart {
			hour += item.CostSun
		}
	}
	if hour+cost > policy.FeeWindowHourSun {
		return fmt.Errorf("tenant hourly fee window exhausted")
	}
	if day+cost > policy.FeeWindowDaySun {
		return fmt.Errorf("tenant daily fee window exhausted")
	}
	// One entry per minute keeps the record bounded (≤ 1 440 entries) while
	// the windows stay exact to the minute.
	minute := now.Unix() - now.Unix()%60
	if n := len(kept); n > 0 && kept[n-1].At == minute {
		kept[n-1].CostSun += cost
	} else {
		kept = append(kept, feeWindowEntry{At: minute, CostSun: cost})
	}
	window.Entries = kept
	payload, err := json.Marshal(window)
	if err != nil {
		return err
	}
	return storage.Put(ctx, &logical.StorageEntry{Key: feeWindowKey(tenantID), Value: payload, SealWrap: true})
}
