package evm

import (
	"crypto/ed25519"
	"fmt"
	"math/big"
	"time"
	"vault-plugin-secrets-evm/internal/json"
)

// PolicyBundleSchemaV1 is the offline-signed tenant security policy (P001 I6).
// Once active it is the only source of verification keys, the approval
// policy, token and fee limits, withdrawal windows and treasury destinations.
const PolicyBundleSchemaV1 = "policy_bundle.v1"

// PolicyActivationDelay is how long the plugin must run with a pending bundle
// published in readiness before the bundle can take effect.
const PolicyActivationDelay = 72 * time.Hour

type PolicyBundle struct {
	SchemaVersion string     `json:"schema_version"`
	Plugin        string     `json:"plugin"`
	TenantID      string     `json:"tenant_id"`
	Revision      int64      `json:"revision"`
	EffectiveFrom time.Time  `json:"effective_from"`
	Keys          BundleKeys `json:"keys"`
	// ApprovalPolicyJWS is the approval_policy.v1 JWS the application sends
	// with every approval bundle; only this exact policy is accepted.
	ApprovalPolicyJWS    string              `json:"approval_policy_jws"`
	TransactionPolicy    TransactionPolicy   `json:"transaction_policy"`
	TreasuryDestinations map[string][]string `json:"treasury_destinations"`
	WithdrawalWindows    WithdrawalWindows   `json:"withdrawal_windows"`
	// Control configures passkeys and the control plane (P001 S3). Without
	// owner control keys the plugin keeps starting armed.
	Control ControlPolicy `json:"control"`
}

// BundleKeys are the public keys the plugin trusts while the bundle is
// active. PolicyPublicKey verifies the next bundle.
type BundleKeys struct {
	PolicyPublicKey         string            `json:"policy_public_key"`
	IntentPublicKey         string            `json:"intent_public_key"`
	RiskAssessmentPublicKey string            `json:"risk_assessment_public_key"`
	PolicyDecisionPublicKey string            `json:"policy_decision_public_key"`
	AdminApprovalPublicKey  string            `json:"admin_approval_public_key"`
	RiskApprovalPublicKey   string            `json:"risk_approval_public_key"`
	AuthorizationKeyring    map[string]string `json:"authorization_keyring"`
}

// WithdrawalWindows bound what leaves the tenant through withdrawals and
// treasury withdrawals, per token in its own units and for the tenant as a
// whole in US cents (P001 I3 in the plugin).
type WithdrawalWindows struct {
	Tokens             []TokenWindow `json:"tokens"`
	TenantHourUSDCents int64         `json:"tenant_hour_usd_cents"`
	TenantDayUSDCents  int64         `json:"tenant_day_usd_cents"`
	// RefundDayUSDCents caps refunds per 24 hours (5 000 USDT in the plan);
	// zero disables refunds.
	RefundDayUSDCents int64 `json:"refund_day_usd_cents,omitempty"`
}

// TokenWindow limits one token. USDCentsPerToken is a conservative (high)
// price used only to charge the tenant-wide window.
type TokenWindow struct {
	Network          string    `json:"network"`
	Standard         string    `json:"standard"`
	Contract         string    `json:"contract"`
	Decimals         int       `json:"decimals"`
	HourMinor        RawAmount `json:"hour_minor"`
	DayMinor         RawAmount `json:"day_minor"`
	USDCentsPerToken int64     `json:"usd_cents_per_token"`
}

// VerifyPolicyBundle checks the offline signature and the bundle contents.
func VerifyPolicyBundle(jws string, policyKey ed25519.PublicKey, tenantID string) (PolicyBundle, error) {
	var bundle PolicyBundle
	payload, err := verifyEdDSAJWS(jws, policyKey, nil)
	if err != nil {
		return bundle, fmt.Errorf("verify policy bundle: %w", err)
	}
	if err := json.UnmarshalStrict(payload, &bundle); err != nil {
		return bundle, fmt.Errorf("decode policy bundle: %w", err)
	}
	if bundle.SchemaVersion != PolicyBundleSchemaV1 || bundle.Plugin != "evm" || bundle.TenantID != tenantID || bundle.Revision <= 0 || bundle.EffectiveFrom.IsZero() {
		return bundle, fmt.Errorf("policy bundle does not match this plugin and tenant")
	}
	if err := bundle.TransactionPolicy.Validate(); err != nil {
		return bundle, fmt.Errorf("transaction policy: %w", err)
	}
	if err := bundle.Control.validate(); err != nil {
		return bundle, fmt.Errorf("control: %w", err)
	}
	if bundle.ApprovalPolicyJWS == "" {
		return bundle, fmt.Errorf("approval policy is required")
	}
	for chainID, addresses := range bundle.TreasuryDestinations {
		if _, ok := bundle.TransactionPolicy.Chains[chainID]; !ok {
			return bundle, fmt.Errorf("treasury chain %s is not in the transaction policy", chainID)
		}
		for _, address := range addresses {
			if normalized, err := NormalizeAddress(address); err != nil || normalized != address {
				return bundle, fmt.Errorf("treasury destination on %s must be an EIP-55 address", chainID)
			}
		}
	}
	return bundle, bundle.WithdrawalWindows.validate(bundle.TransactionPolicy.Chains)
}

func (w WithdrawalWindows) validate(chains map[string]ChainPolicy) error {
	if w.TenantHourUSDCents <= 0 || w.TenantDayUSDCents < w.TenantHourUSDCents {
		return fmt.Errorf("tenant withdrawal windows must be positive and hour ≤ day")
	}
	seen := map[string]bool{}
	for _, token := range w.Tokens {
		key := token.Key()
		if _, ok := chains[token.Network]; seen[key] || !ok {
			return fmt.Errorf("invalid or duplicate token window %s", key)
		}
		seen[key] = true
		switch token.Standard {
		case AssetStandardNative:
			if token.Contract != "" {
				return fmt.Errorf("native token window must not name a contract")
			}
		case AssetStandardERC20:
			if normalized, err := NormalizeAddress(token.Contract); err != nil || normalized != token.Contract {
				return fmt.Errorf("ERC-20 contract in token window must be an EIP-55 address")
			}
		default:
			return fmt.Errorf("unsupported token standard %q", token.Standard)
		}
		if token.Decimals < 0 || token.Decimals > 36 || !token.HourMinor.IsPositive() || token.DayMinor.Cmp(token.HourMinor) < 0 || token.USDCentsPerToken <= 0 {
			return fmt.Errorf("invalid limits in token window %s", key)
		}
	}
	return nil
}

// Key identifies a token as (network, standard, contract).
func (t TokenWindow) Key() string { return t.Network + "|" + t.Standard + "|" + t.Contract }

// USDCents converts an amount to cents at the conservative price, rounding up.
func (t TokenWindow) USDCents(amount RawAmount) (int64, error) {
	value, err := amount.BigInt()
	if err != nil {
		return 0, err
	}
	cents := new(big.Int).Mul(value, big.NewInt(t.USDCentsPerToken))
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(t.Decimals)), nil)
	quotient, remainder := new(big.Int).QuoRem(cents, scale, new(big.Int))
	if remainder.Sign() > 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	if !quotient.IsInt64() {
		return 0, fmt.Errorf("amount is out of range")
	}
	return quotient.Int64(), nil
}

// Window returns the token window for an authorization, if the bundle has one.
func (w WithdrawalWindows) Window(network, standard, contract string) (TokenWindow, bool) {
	for _, token := range w.Tokens {
		if token.Network == network && token.Standard == standard && token.Contract == contract {
			return token, true
		}
	}
	return TokenWindow{}, false
}
