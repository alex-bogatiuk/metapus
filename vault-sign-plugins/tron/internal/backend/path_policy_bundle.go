package backend

import (
	"context"
	"fmt"
	"strings"
	"time"
	"vault-plugin-secrets-tron/internal/json"
	"vault-plugin-secrets-tron/internal/tron"

	"github.com/hashicorp/vault/sdk/framework"
	"github.com/hashicorp/vault/sdk/logical"
)

// maxTickCredit bounds how much uptime one periodic tick may credit to a
// pending bundle. Vault calls the periodic function about once a minute; a
// longer gap means the plugin was not running (sealed, restarted, paused),
// and that time does not count toward the 72-hour wait.
const maxTickCredit = 2 * time.Minute

const pendingPolicyIndexPrefix = "pending-policy/"

// policyBundleState is the tenant's bundle ratchet. Revision only grows; the
// active bundle and the pending one each keep the exact signed JWS.
type policyBundleState struct {
	HighestRevision int64          `json:"highest_revision"`
	Active          *storedBundle  `json:"active,omitempty"`
	Pending         *pendingBundle `json:"pending,omitempty"`
}

type storedBundle struct {
	JWS         string            `json:"jws"`
	Bundle      tron.PolicyBundle `json:"bundle"`
	ActivatedAt time.Time         `json:"activated_at"`
}

type pendingBundle struct {
	JWS        string            `json:"jws"`
	Bundle     tron.PolicyBundle `json:"bundle"`
	UploadedAt time.Time         `json:"uploaded_at"`
	// UptimeMillis is the plugin running time credited while the bundle was
	// published as pending; it survives restarts but never counts downtime.
	UptimeMillis int64 `json:"uptime_millis"`
}

// locked reports whether bundle management has taken over the security
// configuration: after the first upload, config/authorization and
// config/transaction-policy can no longer be written.
func (s policyBundleState) locked() bool { return s.HighestRevision > 0 }

func pathPolicyBundle(b *tronBackend) []*framework.Path {
	return []*framework.Path{{
		Pattern: "tenants/" + framework.GenericNameRegex("tenant_id") + "/config/policy-bundle",
		Fields: map[string]*framework.FieldSchema{
			"tenant_id":  {Type: framework.TypeString},
			"bundle_jws": {Type: framework.TypeString, Required: true, Description: "policy_bundle.v1 signed by the current offline policy key"},
		},
		Operations: map[logical.Operation]framework.OperationHandler{
			logical.UpdateOperation: &framework.PathOperation{Callback: b.pathPolicyBundleWrite},
			logical.ReadOperation:   &framework.PathOperation{Callback: b.pathPolicyBundleRead},
		},
		HelpSynopsis: "Uploads an offline-signed policy bundle; it takes effect after 72 hours of plugin uptime",
	}}
}

func policyBundleStateKey(tenantID string) string {
	return tenantStorageKey(tenantID, "config", "policy-bundle")
}

func (b *tronBackend) getPolicyBundleState(ctx context.Context, storage logical.Storage, tenantID string) (policyBundleState, error) {
	var state policyBundleState
	entry, err := storage.Get(ctx, policyBundleStateKey(tenantID))
	if err != nil || entry == nil {
		return state, err
	}
	return state, json.Unmarshal(entry.Value, &state)
}

func putPolicyBundleState(ctx context.Context, storage logical.Storage, tenantID string, state policyBundleState) error {
	payload, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := storage.Put(ctx, &logical.StorageEntry{Key: policyBundleStateKey(tenantID), Value: payload, SealWrap: true}); err != nil {
		return err
	}
	if state.Pending != nil {
		return storage.Put(ctx, &logical.StorageEntry{Key: pendingPolicyIndexPrefix + tenantID, Value: []byte(tenantID)})
	}
	return storage.Delete(ctx, pendingPolicyIndexPrefix+tenantID)
}

func (b *tronBackend) pathPolicyBundleWrite(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	tenantID := strings.TrimSpace(data.Get("tenant_id").(string))
	if !tenantIDPattern.MatchString(tenantID) {
		return logical.ErrorResponse("tenant_id must be a canonical UUID"), nil
	}
	b.signMu.Lock()
	defer b.signMu.Unlock()
	cfg, err := b.getAuthorizationConfig(ctx, req.Storage, tenantID)
	if err != nil || cfg.SchemaVersion != tenantSigningConfigSchemaV3 {
		return logical.ErrorResponse("authorization config is not set"), nil
	}
	state, err := b.getPolicyBundleState(ctx, req.Storage, tenantID)
	if err != nil {
		return logical.ErrorResponse("policy bundle state unavailable"), nil
	}
	// The next bundle is verified by the offline key the plugin trusts now:
	// the active bundle's, or the bootstrap configuration's before the first.
	currentKey := cfg.PolicyPublicKey
	if state.Active != nil {
		currentKey = state.Active.Bundle.Keys.PolicyPublicKey
	}
	policyKey, err := parseConfigPublicKey("policy", currentKey)
	if err != nil {
		return logical.ErrorResponse("policy public key unavailable"), nil
	}
	jws := strings.TrimSpace(data.Get("bundle_jws").(string))
	bundle, err := tron.VerifyPolicyBundle(jws, policyKey, tenantID)
	if err != nil {
		return logical.ErrorResponse("invalid policy bundle: %v", err), nil
	}
	if bundle.Revision <= state.HighestRevision {
		return logical.ErrorResponse("policy bundle revision must be greater than %d", state.HighestRevision), nil
	}
	if _, err := bundleConfig(cfg, bundle).approvalPublicKeys(); err != nil {
		return logical.ErrorResponse("invalid policy bundle keys: %v", err), nil
	}
	if _, err := bundleConfig(cfg, bundle).authorizationPublicKeys(tenantID); err != nil {
		return logical.ErrorResponse("invalid policy bundle authorization keyring: %v", err), nil
	}
	state.HighestRevision = bundle.Revision
	state.Pending = &pendingBundle{JWS: jws, Bundle: bundle, UploadedAt: b.clock.Now()}
	if err := putPolicyBundleState(ctx, req.Storage, tenantID, state); err != nil {
		return logical.ErrorResponse("failed to save policy bundle"), nil
	}
	b.Logger().Warn("policy bundle uploaded and pending", "tenant_id", tenantID, "revision", bundle.Revision, "effective_from", bundle.EffectiveFrom)
	return &logical.Response{Data: policyBundleStatus(state)}, nil
}

func (b *tronBackend) pathPolicyBundleRead(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	state, err := b.getPolicyBundleState(ctx, req.Storage, data.Get("tenant_id").(string))
	if err != nil {
		return logical.ErrorResponse("policy bundle state unavailable"), nil
	}
	return &logical.Response{Data: policyBundleStatus(state)}, nil
}

// policyBundleStatus is the non-secret view published in readiness: every
// pending bundle is visible to the worker, PS and the audit alerter.
func policyBundleStatus(state policyBundleState) map[string]any {
	status := map[string]any{"policy_bundle_locked": state.locked(), "policy_bundle_revision": int64(0), "pending_policy": nil}
	if state.Active != nil {
		status["policy_bundle_revision"] = state.Active.Bundle.Revision
		status["policy_bundle_activated_at"] = state.Active.ActivatedAt
	}
	if state.Pending != nil {
		remaining := tron.PolicyActivationDelay - time.Duration(state.Pending.UptimeMillis)*time.Millisecond
		status["pending_policy"] = map[string]any{
			"revision": state.Pending.Bundle.Revision, "effective_from": state.Pending.Bundle.EffectiveFrom,
			"uploaded_at": state.Pending.UploadedAt, "remaining_uptime_seconds": int64(max(remaining, 0).Seconds()),
		}
	}
	return status
}

// periodic credits plugin uptime to pending bundles and activates those that
// have waited 72 hours of uptime and reached effective_from.
func (b *tronBackend) periodic(ctx context.Context, req *logical.Request) error {
	b.tickMu.Lock()
	now := b.clock.Monotonic()
	first := !b.ticked
	delta, credit := time.Duration(0), time.Duration(0)
	if !first {
		delta = now - b.lastTick
		credit = min(delta, maxTickCredit)
	}
	b.lastTick, b.ticked = now, true
	b.tickMu.Unlock()

	if err := b.periodicClockGuard(ctx, req.Storage, delta, first); err != nil {
		b.Logger().Error("clock guard failed", "error", err)
	}

	tenants, err := req.Storage.List(ctx, pendingPolicyIndexPrefix)
	if err != nil {
		return err
	}
	for _, tenantID := range tenants {
		if !tenantIDPattern.MatchString(tenantID) {
			continue
		}
		if err := b.advancePendingBundle(ctx, req.Storage, tenantID, credit); err != nil {
			b.Logger().Error("pending policy bundle update failed", "tenant_id", tenantID, "error", err)
		}
	}
	return nil
}

func (b *tronBackend) advancePendingBundle(ctx context.Context, storage logical.Storage, tenantID string, credit time.Duration) error {
	b.signMu.Lock()
	defer b.signMu.Unlock()
	state, err := b.getPolicyBundleState(ctx, storage, tenantID)
	if err != nil {
		return err
	}
	if state.Pending == nil {
		return storage.Delete(ctx, pendingPolicyIndexPrefix+tenantID)
	}
	state.Pending.UptimeMillis += credit.Milliseconds()
	wall := b.clock.Now()
	if time.Duration(state.Pending.UptimeMillis)*time.Millisecond >= tron.PolicyActivationDelay && !wall.Before(state.Pending.Bundle.EffectiveFrom) {
		state.Active = &storedBundle{JWS: state.Pending.JWS, Bundle: state.Pending.Bundle, ActivatedAt: wall}
		state.Pending = nil
		b.Logger().Warn("policy bundle activated", "tenant_id", tenantID, "revision", state.Active.Bundle.Revision)
	}
	return putPolicyBundleState(ctx, storage, tenantID, state)
}

// bundleConfig replaces every key the bundle governs in the bootstrap
// configuration; the HD seed stays where it is.
func bundleConfig(cfg authorizationConfig, bundle tron.PolicyBundle) authorizationConfig {
	cfg.AuthorizationKeyring = bundle.Keys.AuthorizationKeyring
	cfg.PolicyPublicKey = bundle.Keys.PolicyPublicKey
	cfg.IntentPublicKey = bundle.Keys.IntentPublicKey
	cfg.RiskAssessmentPublicKey = bundle.Keys.RiskAssessmentPublicKey
	cfg.PolicyDecisionPublicKey = bundle.Keys.PolicyDecisionPublicKey
	cfg.AdminApprovalPublicKey = bundle.Keys.AdminApprovalPublicKey
	cfg.RiskApprovalPublicKey = bundle.Keys.RiskApprovalPublicKey
	return cfg
}

// effectivePolicy is what signing uses: the active bundle when there is one,
// otherwise the bootstrap configuration and the S1 transaction policy.
type effectivePolicy struct {
	cfg               authorizationConfig
	transactionPolicy tron.TransactionPolicy
	bundle            *tron.PolicyBundle
	bundleJWS         string
	revoked           []string
}

func (b *tronBackend) effectivePolicy(ctx context.Context, storage logical.Storage, tenantID string) (effectivePolicy, error) {
	cfg, err := b.getAuthorizationConfig(ctx, storage, tenantID)
	if err != nil {
		return effectivePolicy{}, err
	}
	if cfg.SchemaVersion != tenantSigningConfigSchemaV3 {
		return effectivePolicy{}, fmt.Errorf("authorization config is not set")
	}
	state, err := b.getPolicyBundleState(ctx, storage, tenantID)
	if err != nil {
		return effectivePolicy{}, err
	}
	if state.Active != nil {
		bundle := state.Active.Bundle
		policy := effectivePolicy{cfg: bundleConfig(cfg, bundle), transactionPolicy: bundle.TransactionPolicy, bundle: &bundle, bundleJWS: state.Active.JWS}
		control, err := b.getControlState(ctx, storage, tenantID)
		if err != nil {
			return effectivePolicy{}, err
		}
		policy.revoked = control.RevokedCredentials
		return policy, applyControl(&policy, control)
	}
	policy, err := b.getTransactionPolicy(ctx, storage, tenantID)
	if err != nil {
		return effectivePolicy{}, err
	}
	if policy.SchemaVersion != transactionPolicySchemaV1 {
		return effectivePolicy{}, fmt.Errorf("transaction policy is not configured")
	}
	return effectivePolicy{cfg: cfg, transactionPolicy: policy.TransactionPolicy}, nil
}

// approvalPolicyDigest is the payload digest of the bundle's approval policy,
// or "" before any bundle is active.
func (p effectivePolicy) approvalPolicyDigest() (string, error) {
	if p.bundle == nil {
		return "", nil
	}
	return tron.IntentJWSPayloadDigest(p.bundle.ApprovalPolicyJWS)
}
