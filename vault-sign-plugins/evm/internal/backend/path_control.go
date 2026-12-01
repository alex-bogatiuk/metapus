package backend

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
	"vault-plugin-secrets-evm/internal/evm"
	"vault-plugin-secrets-evm/internal/json"

	"github.com/hashicorp/vault/sdk/framework"
	"github.com/hashicorp/vault/sdk/logical"
)

const (
	pluginID = "evm"
	// clockDriftLimit pauses signing when wall time and monotonic time move
	// apart by more than this between ticks (P001 I8).
	clockDriftLimit = 5 * time.Minute
	// clockBehindLimit pauses signing at start when the wall clock is behind
	// the last time the plugin saw by more than this.
	clockBehindLimit         = 30 * time.Second
	controlTenantIndexPrefix = "control-tenants/"
	clockGuardKey            = "clock-guard"
)

// controlState is the tenant's control plane state in Raft. The arming flag
// and the nonce live only in process memory.
type controlState struct {
	Epoch              int64                  `json:"epoch"`
	Paused             bool                   `json:"paused"`
	PauseReasons       []string               `json:"pause_reasons,omitempty"`
	PausedNetworks     []string               `json:"paused_networks,omitempty"`
	RevokedCredentials []string               `json:"revoked_credentials,omitempty"`
	LoweredWindows     *evm.WithdrawalWindows `json:"lowered_windows,omitempty"`
	RemovedTreasury    map[string][]string    `json:"removed_treasury,omitempty"`
	PSKeysRevoked      bool                   `json:"ps_keys_revoked,omitempty"`
	StandbyRevision    int64                  `json:"standby_revision,omitempty"`
	MinBundleRevision  int64                  `json:"min_bundle_revision,omitempty"`
}

func controlStateKey(tenantID string) string { return tenantStorageKey(tenantID, "control") }

func (b *evmBackend) getControlState(ctx context.Context, storage logical.Storage, tenantID string) (controlState, error) {
	var state controlState
	entry, err := storage.Get(ctx, controlStateKey(tenantID))
	if err != nil || entry == nil {
		return state, err
	}
	return state, json.Unmarshal(entry.Value, &state)
}

func putControlState(ctx context.Context, storage logical.Storage, tenantID string, state controlState) error {
	payload, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := storage.Put(ctx, &logical.StorageEntry{Key: controlStateKey(tenantID), Value: payload, SealWrap: true}); err != nil {
		return err
	}
	return storage.Put(ctx, &logical.StorageEntry{Key: controlTenantIndexPrefix + tenantID, Value: []byte(tenantID)})
}

// nonce returns the tenant's current control nonce, creating one after a
// process start. It is never stored, so a restored snapshot cannot replay
// an old assertion.
func (b *evmBackend) nonce(tenantID string) string {
	b.controlMu.Lock()
	defer b.controlMu.Unlock()
	if b.nonces == nil {
		b.nonces = map[string]string{}
	}
	if nonce, ok := b.nonces[tenantID]; ok {
		return nonce
	}
	nonce := newNonce()
	b.nonces[tenantID] = nonce
	return nonce
}

func (b *evmBackend) rotateNonce(tenantID string) {
	b.controlMu.Lock()
	defer b.controlMu.Unlock()
	if b.nonces == nil {
		b.nonces = map[string]string{}
	}
	b.nonces[tenantID] = newNonce()
}

func newNonce() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return hex.EncodeToString(raw)
}

func (b *evmBackend) armed(tenantID string) bool {
	b.controlMu.Lock()
	defer b.controlMu.Unlock()
	return b.armedTenants[tenantID]
}

func (b *evmBackend) setArmed(tenantID string, armed bool) {
	b.controlMu.Lock()
	defer b.controlMu.Unlock()
	if b.armedTenants == nil {
		b.armedTenants = map[string]bool{}
	}
	b.armedTenants[tenantID] = armed
}

// signingGate refuses signing while the control plane is engaged and the
// tenant is paused, or the process has not been reconciled since start.
func (b *evmBackend) signingGate(ctx context.Context, storage logical.Storage, tenantID, network string, policy effectivePolicy) error {
	if policy.bundle == nil || !policy.bundle.Control.Enabled() {
		return nil
	}
	state, err := b.getControlState(ctx, storage, tenantID)
	if err != nil {
		return fmt.Errorf("control state unavailable")
	}
	if state.Paused || slices.Contains(state.PausedNetworks, network) {
		return fmt.Errorf("signing is paused: %s", strings.Join(state.PauseReasons, ", "))
	}
	if !b.armed(tenantID) {
		return fmt.Errorf("signer disarmed: reconcile-and-unpause is required after start")
	}
	return nil
}

func pathControl(b *evmBackend) []*framework.Path {
	tenant := "tenants/" + framework.GenericNameRegex("tenant_id")
	request := map[string]*framework.FieldSchema{
		"tenant_id":  {Type: framework.TypeString},
		"issued_at":  {Type: framework.TypeString, Description: "RFC 3339 time the assertions were requested"},
		"expires_at": {Type: framework.TypeString, Description: "RFC 3339 expiry, at most 15 minutes after issued_at"},
		"assertions": {Type: framework.TypeSlice, Description: "WebAuthn assertions over the control challenge"},
	}
	with := func(extra map[string]*framework.FieldSchema) map[string]*framework.FieldSchema {
		fields := map[string]*framework.FieldSchema{}
		for key, value := range request {
			fields[key] = value
		}
		for key, value := range extra {
			fields[key] = value
		}
		return fields
	}
	update := func(callback framework.OperationFunc) map[logical.Operation]framework.OperationHandler {
		return map[logical.Operation]framework.OperationHandler{logical.UpdateOperation: &framework.PathOperation{Callback: callback}}
	}
	return []*framework.Path{
		{Pattern: tenant + "/control/pause", Fields: map[string]*framework.FieldSchema{
			"tenant_id": {Type: framework.TypeString},
			"network":   {Type: framework.TypeString, Description: "Pause one network; empty pauses the tenant"},
			"reason":    {Type: framework.TypeString, Required: true},
		}, Operations: update(b.pathControlPause), HelpSynopsis: "Pauses signing; idempotent, needs no assertion"},
		{Pattern: tenant + "/control/override", Fields: with(map[string]*framework.FieldSchema{
			"operation": {Type: framework.TypeString, Required: true},
			"params":    {Type: framework.TypeMap},
		}), Operations: update(b.pathControlOverride), HelpSynopsis: "Tightens the active policy with approver or owner assertions"},
		{Pattern: tenant + "/control/reconcile-and-unpause", Fields: with(map[string]*framework.FieldSchema{
			"reconcile": {Type: framework.TypeMap, Required: true},
		}), Operations: update(b.pathControlUnpause), HelpSynopsis: "Merges reconciled state additively and arms the signer"},
		{Pattern: tenant + "/control/cancel-pending-policy", Fields: with(nil),
			Operations: update(b.pathControlCancelPending), HelpSynopsis: "Cancels the pending policy bundle with an approver assertion"},
		{Pattern: tenant + "/control/switch-ps-standby", Fields: with(nil),
			Operations: update(b.pathControlSwitchStandby), HelpSynopsis: "Switches irreversibly to the standby policy-server keys"},
		{Pattern: tenant + "/security/events", Fields: map[string]*framework.FieldSchema{"tenant_id": {Type: framework.TypeString}},
			Operations:   map[logical.Operation]framework.OperationHandler{logical.ReadOperation: &framework.PathOperation{Callback: b.pathSecurityEvents}},
			HelpSynopsis: "Lists recent security events: rejected signatures, assertions and tampered fields"},
		{Pattern: tenant + "/wallets/inventory", Fields: map[string]*framework.FieldSchema{"tenant_id": {Type: framework.TypeString}},
			Operations:   map[logical.Operation]framework.OperationHandler{logical.ReadOperation: &framework.PathOperation{Callback: b.pathWalletsInventory}},
			HelpSynopsis: "Lists the tenant's derived wallet addresses; no keys"},
	}
}

func (b *evmBackend) pathControlPause(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	tenantID := data.Get("tenant_id").(string)
	if !tenantIDPattern.MatchString(tenantID) {
		return logical.ErrorResponse("tenant_id must be a canonical UUID"), nil
	}
	reason := strings.TrimSpace(data.Get("reason").(string))
	if reason == "" || len(reason) > 200 {
		return logical.ErrorResponse("reason is required"), nil
	}
	network := strings.TrimSpace(data.Get("network").(string))
	if network != "" && !evm.CanonicalChainID(network) {
		return logical.ErrorResponse("unsupported network"), nil
	}
	b.signMu.Lock()
	defer b.signMu.Unlock()
	state, err := b.getControlState(ctx, req.Storage, tenantID)
	if err != nil {
		return logical.ErrorResponse("control state unavailable"), nil
	}
	// Pausing changes neither the epoch nor the nonce, and an active pause is
	// left as it is, so repeated pauses cannot invalidate assertions that
	// people are collecting for an unpause or a key switch.
	if !b.pause(&state, network, reason) {
		return &logical.Response{Data: map[string]any{"paused": true, "changed": false}}, nil
	}
	if err := putControlState(ctx, req.Storage, tenantID, state); err != nil {
		return logical.ErrorResponse("failed to save control state"), nil
	}
	b.recordSecurityEvent(ctx, req.Storage, tenantID, "pause", reason)
	b.Logger().Warn("signing paused", "tenant_id", tenantID, "network", network, "reason", reason)
	return &logical.Response{Data: map[string]any{"paused": true, "changed": true}}, nil
}

func (b *evmBackend) pause(state *controlState, network, reason string) bool {
	if state.Paused || (network != "" && slices.Contains(state.PausedNetworks, network)) {
		return false
	}
	if network == "" {
		state.Paused = true
	} else {
		state.PausedNetworks = append(state.PausedNetworks, network)
	}
	state.PauseReasons = append(state.PauseReasons, reason)
	return true
}

// controlCall is a verified control request: the bundle it was checked
// against, the signers and the state to update.
type controlCall struct {
	tenantID    string
	bundle      evm.PolicyBundle
	bundleState policyBundleState
	state       controlState
	signers     []evm.Signer
}

// verifyControl checks the assertions of a control call against the
// challenge over the current epoch and nonce. origins lists the origins the
// action accepts.
func (b *evmBackend) verifyControl(ctx context.Context, storage logical.Storage, data *framework.FieldData, action string, params any, origins []string) (controlCall, error) {
	call := controlCall{tenantID: data.Get("tenant_id").(string)}
	if !tenantIDPattern.MatchString(call.tenantID) {
		return call, fmt.Errorf("tenant_id must be a canonical UUID")
	}
	bundleState, err := b.getPolicyBundleState(ctx, storage, call.tenantID)
	if err != nil {
		return call, fmt.Errorf("policy bundle state unavailable")
	}
	if bundleState.Active == nil || !bundleState.Active.Bundle.Control.Enabled() {
		return call, fmt.Errorf("the active policy bundle does not configure the control plane")
	}
	call.bundleState, call.bundle = bundleState, bundleState.Active.Bundle
	if call.state, err = b.getControlState(ctx, storage, call.tenantID); err != nil {
		return call, fmt.Errorf("control state unavailable")
	}
	var request evm.ControlRequest
	if err := decodeField(data, "issued_at", &request.IssuedAt); err != nil {
		return call, err
	}
	if err := decodeField(data, "expires_at", &request.ExpiresAt); err != nil {
		return call, err
	}
	if err := decodeField(data, "assertions", &request.Assertions); err != nil {
		return call, err
	}
	now := b.clock.Now()
	if err := evm.CheckControlWindow(request, now); err != nil {
		return call, err
	}
	paramsDigest, err := digestParams(params)
	if err != nil {
		return call, err
	}
	challenge := evm.ControlChallenge(pluginID, call.tenantID, call.state.Epoch, b.nonce(call.tenantID), action, paramsDigest, request.IssuedAt, request.ExpiresAt)
	var lastErr error
	for _, origin := range origins {
		origin := call.bundle.Control.Origin(origin)
		signers, err := evm.VerifyControlAssertions(call.bundle.Control, call.state.RevokedCredentials, origin, challenge, request.Assertions)
		if err == nil {
			call.signers = signers
			return call, nil
		}
		lastErr = err
	}
	b.recordSecurityEvent(ctx, storage, call.tenantID, "control_assertion_rejected", action+": "+lastErr.Error())
	return call, lastErr
}

// commit applies a verified call: the new epoch goes to Raft and the nonce
// is replaced, so the same assertions cannot be used again.
func (b *evmBackend) commit(ctx context.Context, storage logical.Storage, call controlCall, event string) error {
	call.state.Epoch++
	if err := putControlState(ctx, storage, call.tenantID, call.state); err != nil {
		return err
	}
	b.rotateNonce(call.tenantID)
	b.recordSecurityEvent(ctx, storage, call.tenantID, "control", event)
	b.Logger().Warn("control call applied", "tenant_id", call.tenantID, "event", event, "epoch", call.state.Epoch)
	return nil
}

// digestParams hashes the canonical JSON of the parameters: objects with
// sorted keys and no insignificant whitespace, the form the static control
// page computes in the browser. Go field order therefore does not matter.
func digestParams(params any) (string, error) {
	payload, err := json.Marshal(params)
	if err != nil {
		return "", fmt.Errorf("encode control parameters: %w", err)
	}
	var generic any
	if err := json.Unmarshal(payload, &generic); err != nil {
		return "", fmt.Errorf("encode control parameters: %w", err)
	}
	canonical, err := json.MarshalNoHTMLEscape(generic)
	if err != nil {
		return "", fmt.Errorf("encode control parameters: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func decodeField(data *framework.FieldData, name string, out any) error {
	raw, ok := data.GetOk(name)
	if !ok {
		return fmt.Errorf("%s is required", name)
	}
	payload, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("invalid %s", name)
	}
	if err := json.Unmarshal(payload, out); err != nil {
		return fmt.Errorf("invalid %s", name)
	}
	return nil
}

// principals splits signers into approvers and the owner.
func principals(signers []evm.Signer) (approvers int, owner bool) {
	for _, signer := range signers {
		if signer.ApproverID == evm.OwnerApproverID {
			owner = true
		} else {
			approvers++
		}
	}
	return approvers, owner
}

type overrideParams struct {
	Operation string         `json:"operation"`
	Params    map[string]any `json:"params"`
}

// pathControlOverride tightens the active policy. One approver may revoke a
// credential (but not the last one of another approver) and pause; lowering
// windows, removing treasury addresses and revoking the policy-server keys
// need two approvers or the owner.
func (b *evmBackend) pathControlOverride(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	params := overrideParams{Operation: data.Get("operation").(string)}
	if raw, ok := data.GetOk("params"); ok {
		params.Params, _ = raw.(map[string]any)
	}
	b.signMu.Lock()
	defer b.signMu.Unlock()
	call, err := b.verifyControl(ctx, req.Storage, data, evm.ControlActionOverride, params, []string{"control"})
	if err != nil {
		return logical.ErrorResponse("override denied: %v", err), nil
	}
	approvers, owner := principals(call.signers)
	strong := approvers >= 2 || owner
	str := func(key string) string { value, _ := params.Params[key].(string); return strings.TrimSpace(value) }
	switch params.Operation {
	case "pause":
		b.pause(&call.state, str("network"), "override: "+str("reason"))
	case "revoke_credential":
		credential := str("credential_id")
		holder, ok := call.bundle.Control.OwnerOf(credential)
		if !ok {
			return logical.ErrorResponse("unknown credential"), nil
		}
		active := 0
		for _, c := range call.bundle.Control.ApproverCredentials(holder) {
			if !slices.Contains(call.state.RevokedCredentials, c.CredentialID) {
				active++
			}
		}
		ownSigner := slices.ContainsFunc(call.signers, func(s evm.Signer) bool { return s.ApproverID == holder })
		if active <= 1 && !ownSigner && !strong {
			return logical.ErrorResponse("revoking the last credential of another approver needs a second person or the owner"), nil
		}
		if !slices.Contains(call.state.RevokedCredentials, credential) {
			call.state.RevokedCredentials = append(call.state.RevokedCredentials, credential)
		}
	case "lower_windows":
		if !strong {
			return logical.ErrorResponse("lowering limits needs two approvers or the owner"), nil
		}
		var windows evm.WithdrawalWindows
		if err := remarshal(params.Params["withdrawal_windows"], &windows); err != nil {
			return logical.ErrorResponse("invalid withdrawal_windows"), nil
		}
		current := call.bundle.WithdrawalWindows
		if call.state.LoweredWindows != nil {
			current = *call.state.LoweredWindows
		}
		if err := requireLower(windows, current); err != nil {
			return logical.ErrorResponse("override must only tighten: %v", err), nil
		}
		call.state.LoweredWindows = &windows
	case "remove_treasury_address":
		if !strong {
			return logical.ErrorResponse("removing a treasury address needs two approvers or the owner"), nil
		}
		if call.state.RemovedTreasury == nil {
			call.state.RemovedTreasury = map[string][]string{}
		}
		call.state.RemovedTreasury[str("network")] = append(call.state.RemovedTreasury[str("network")], str("address"))
	case "revoke_ps_keys":
		if !strong {
			return logical.ErrorResponse("revoking the policy-server keys needs two approvers or the owner"), nil
		}
		call.state.PSKeysRevoked = true
	default:
		return logical.ErrorResponse("unsupported override operation"), nil
	}
	if err := b.commit(ctx, req.Storage, call, "override "+params.Operation); err != nil {
		return logical.ErrorResponse("failed to save control state"), nil
	}
	return &logical.Response{Data: map[string]any{"epoch": call.state.Epoch}}, nil
}

// requireLower accepts new windows only when every limit is at most the
// current one and no token gains a window it did not have.
func requireLower(next, current evm.WithdrawalWindows) error {
	if next.TenantHourUSDCents > current.TenantHourUSDCents || next.TenantDayUSDCents > current.TenantDayUSDCents {
		return fmt.Errorf("tenant window is higher")
	}
	for _, token := range next.Tokens {
		existing, ok := current.Window(token.Network, token.Standard, token.Contract)
		if !ok || token.HourMinor.Cmp(existing.HourMinor) > 0 || token.DayMinor.Cmp(existing.DayMinor) > 0 || token.USDCentsPerToken < existing.USDCentsPerToken {
			return fmt.Errorf("token window %s is new or higher", token.Key())
		}
	}
	return nil
}

func remarshal(in, out any) error {
	payload, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.UnmarshalStrict(payload, out)
}

// reconcilePayload is the state loaded from the audit WORM store and the
// networks after a restart, unseal or restore. It only ever adds to what the
// plugin already has.
type reconcilePayload struct {
	MinBundleRevision  int64            `json:"min_bundle_revision"`
	ConsumedIntents    []string         `json:"consumed_intents"`
	ConsumedBasis      []consumedBasis  `json:"consumed_basis"`
	AuthorizationIDs   []string         `json:"authorization_ids"`
	RevokedCredentials []string         `json:"revoked_credentials"`
	StandbyRevision    int64            `json:"standby_revision"`
	FeeWindow          []feeWindowEntry `json:"fee_window"`
	WithdrawalWindow   withdrawalWindow `json:"withdrawal_window"`
}

type consumedBasis struct {
	Purpose   string `json:"purpose"`
	BasisType string `json:"basis_type"`
	BasisID   string `json:"basis_id"`
	Attempt   int    `json:"attempt,omitempty"`
}

// pathControlUnpause reconciles and arms the signer. It needs two different
// people (two approvers, or an approver and the owner); in stage 1 the owner
// alone when the bundle allows it.
func (b *evmBackend) pathControlUnpause(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	var payload reconcilePayload
	if err := remarshal(data.Get("reconcile"), &payload); err != nil {
		return logical.ErrorResponse("invalid reconcile payload: %v", err), nil
	}
	b.signMu.Lock()
	defer b.signMu.Unlock()
	call, err := b.verifyControl(ctx, req.Storage, data, evm.ControlActionUnpause, payload, []string{"control"})
	if err != nil {
		return logical.ErrorResponse("unpause denied: %v", err), nil
	}
	approvers, owner := principals(call.signers)
	ownerAlone := owner && call.bundle.Control.OwnerMayUnpauseAlone
	if approvers+boolInt(owner) < 2 && !ownerAlone {
		return logical.ErrorResponse("unpause needs two people: two approvers or an approver and the owner"), nil
	}
	if call.bundle.Revision < payload.MinBundleRevision {
		return logical.ErrorResponse("active bundle revision %d is older than the reconciled %d", call.bundle.Revision, payload.MinBundleRevision), nil
	}
	if err := b.applyReconcile(ctx, req.Storage, call.tenantID, &call.state, payload); err != nil {
		return logical.ErrorResponse("reconcile failed: %v", err), nil
	}
	call.state.Paused, call.state.PausedNetworks, call.state.PauseReasons = false, nil, nil
	if err := b.commit(ctx, req.Storage, call, "reconcile-and-unpause"); err != nil {
		return logical.ErrorResponse("failed to save control state"), nil
	}
	if err := b.saveClockGuard(ctx, req.Storage, b.clock.Now()); err != nil {
		return logical.ErrorResponse("failed to save clock guard"), nil
	}
	b.setArmed(call.tenantID, true)
	return &logical.Response{Data: map[string]any{"epoch": call.state.Epoch, "armed": true}}, nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// applyReconcile merges the payload into the plugin state: consumed records
// become tombstones that never match a new request, windows take the maximum
// of each minute, revocations and the standby switch are kept.
func (b *evmBackend) applyReconcile(ctx context.Context, storage logical.Storage, tenantID string, state *controlState, payload reconcilePayload) error {
	// A tombstone replacement record never matches a real transaction, so
	// neither a new signature nor a replacement generation is possible for
	// a business intent that was already signed before the restore.
	tombstone := func(key string) error {
		entry, err := storage.Get(ctx, key)
		if err != nil || entry != nil {
			return err
		}
		record, _ := json.Marshal(replacementIntentRecord{SemanticDigest: "reconciled"})
		return storage.Put(ctx, &logical.StorageEntry{Key: key, Value: record, SealWrap: true})
	}
	for _, digest := range payload.ConsumedIntents {
		if err := tombstone(tenantStorageKey(tenantID, "approval-intents", safeStoragePart(digest))); err != nil {
			return err
		}
	}
	for _, basis := range payload.ConsumedBasis {
		key := tenantStorageKey(tenantID, "business-intents", safeStoragePart(basis.Purpose), safeStoragePart(basis.BasisType), safeStoragePart(basis.BasisID), safeStoragePart(strconv.Itoa(max(basis.Attempt, 1))))
		if basis.BasisType == "CryptoAMLWithdrawalLine" {
			key = tenantStorageKey(tenantID, "approval-source-lines", safeStoragePart(basis.BasisID))
		}
		if err := tombstone(key); err != nil {
			return err
		}
	}
	for _, id := range payload.AuthorizationIDs {
		key := signatureStorageKey(tenantID, id)
		entry, err := storage.Get(ctx, key)
		if err != nil {
			return err
		}
		if entry == nil {
			record, _ := json.Marshal(signatureRecord{UnsignedFingerprint: "reconciled"})
			if err := storage.Put(ctx, &logical.StorageEntry{Key: key, Value: record, SealWrap: true}); err != nil {
				return err
			}
		}
	}
	for _, credential := range payload.RevokedCredentials {
		if !slices.Contains(state.RevokedCredentials, credential) {
			state.RevokedCredentials = append(state.RevokedCredentials, credential)
		}
	}
	state.StandbyRevision = max(state.StandbyRevision, payload.StandbyRevision)
	state.MinBundleRevision = max(state.MinBundleRevision, payload.MinBundleRevision)
	if err := mergeFeeWindow(ctx, storage, tenantID, payload.FeeWindow); err != nil {
		return err
	}
	return mergeWithdrawalWindow(ctx, storage, tenantID, payload.WithdrawalWindow)
}

func mergeFeeWindow(ctx context.Context, storage logical.Storage, tenantID string, entries []feeWindowEntry) error {
	var window feeWindow
	if entry, err := storage.Get(ctx, feeWindowKey(tenantID)); err != nil {
		return err
	} else if entry != nil {
		if err := json.Unmarshal(entry.Value, &window); err != nil {
			return err
		}
	}
	byMinute := map[int64]int64{}
	for _, item := range append(window.Entries, entries...) {
		byMinute[item.At] = max(byMinute[item.At], item.FeeWei)
	}
	window.Entries = window.Entries[:0]
	for at, cost := range byMinute {
		window.Entries = append(window.Entries, feeWindowEntry{At: at, FeeWei: cost})
	}
	slices.SortFunc(window.Entries, func(a, b feeWindowEntry) int { return int(a.At - b.At) })
	payload, err := json.Marshal(window)
	if err != nil {
		return err
	}
	return storage.Put(ctx, &logical.StorageEntry{Key: feeWindowKey(tenantID), Value: payload, SealWrap: true})
}

func mergeWithdrawalWindow(ctx context.Context, storage logical.Storage, tenantID string, incoming withdrawalWindow) error {
	var window withdrawalWindow
	if entry, err := storage.Get(ctx, withdrawalWindowKey(tenantID)); err != nil {
		return err
	} else if entry != nil {
		if err := json.Unmarshal(entry.Value, &window); err != nil {
			return err
		}
	}
	if window.Tokens == nil {
		window.Tokens = map[string][]tokenBucket{}
	}
	for key, buckets := range incoming.Tokens {
		byMinute := map[int64]*big.Int{}
		for _, bucket := range append(window.Tokens[key], buckets...) {
			value, ok := new(big.Int).SetString(bucket.Minor, 10)
			if !ok {
				return fmt.Errorf("invalid withdrawal bucket")
			}
			if current, seen := byMinute[bucket.At]; !seen || value.Cmp(current) > 0 {
				byMinute[bucket.At] = value
			}
		}
		merged := make([]tokenBucket, 0, len(byMinute))
		for at, value := range byMinute {
			merged = append(merged, tokenBucket{At: at, Minor: value.String()})
		}
		slices.SortFunc(merged, func(a, b tokenBucket) int { return int(a.At - b.At) })
		window.Tokens[key] = merged
	}
	cents := map[int64]int64{}
	for _, bucket := range append(window.Tenant, incoming.Tenant...) {
		cents[bucket.At] = max(cents[bucket.At], bucket.Cents)
	}
	window.Tenant = window.Tenant[:0]
	for at, value := range cents {
		window.Tenant = append(window.Tenant, centsBucket{At: at, Cents: value})
	}
	slices.SortFunc(window.Tenant, func(a, b centsBucket) int { return int(a.At - b.At) })
	payload, err := json.Marshal(window)
	if err != nil {
		return err
	}
	return storage.Put(ctx, &logical.StorageEntry{Key: withdrawalWindowKey(tenantID), Value: payload, SealWrap: true})
}

// pathControlCancelPending drops the pending bundle with one approver's
// assertion from the control page or the policy server's approval page.
func (b *evmBackend) pathControlCancelPending(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	b.signMu.Lock()
	defer b.signMu.Unlock()
	call, err := b.verifyControl(ctx, req.Storage, data, evm.ControlActionCancelPending, map[string]string{}, []string{"control", "approve"})
	if err != nil {
		return logical.ErrorResponse("cancel denied: %v", err), nil
	}
	if approvers, _ := principals(call.signers); approvers == 0 {
		return logical.ErrorResponse("cancelling a pending bundle needs an approver"), nil
	}
	if call.bundleState.Pending == nil {
		return logical.ErrorResponse("there is no pending policy bundle"), nil
	}
	revision := call.bundleState.Pending.Bundle.Revision
	call.bundleState.Pending = nil
	if err := putPolicyBundleState(ctx, req.Storage, call.tenantID, call.bundleState); err != nil {
		return logical.ErrorResponse("failed to save policy bundle state"), nil
	}
	if err := b.commit(ctx, req.Storage, call, fmt.Sprintf("cancel pending bundle %d", revision)); err != nil {
		return logical.ErrorResponse("failed to save control state"), nil
	}
	return &logical.Response{Data: map[string]any{"cancelled_revision": revision, "epoch": call.state.Epoch}}, nil
}

// pathControlSwitchStandby replaces the policy-server keys with the standby
// set: two approvers and the owner, once per bundle revision, irreversible.
// Limits are not touched.
func (b *evmBackend) pathControlSwitchStandby(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	b.signMu.Lock()
	defer b.signMu.Unlock()
	call, err := b.verifyControl(ctx, req.Storage, data, evm.ControlActionSwitchStandby, map[string]string{}, []string{"control"})
	if err != nil {
		return logical.ErrorResponse("switch denied: %v", err), nil
	}
	if approvers, owner := principals(call.signers); approvers < 2 || !owner {
		return logical.ErrorResponse("switching to the standby keys needs two approvers and the owner"), nil
	}
	if call.bundle.Control.StandbyKeys == nil {
		return logical.ErrorResponse("the active bundle has no standby keys"), nil
	}
	if call.state.StandbyRevision >= call.bundle.Revision {
		return logical.ErrorResponse("the standby keys were already switched in bundle revision %d", call.state.StandbyRevision), nil
	}
	call.state.StandbyRevision = call.bundle.Revision
	call.state.PSKeysRevoked = false
	if err := b.commit(ctx, req.Storage, call, "switch to standby policy-server keys"); err != nil {
		return logical.ErrorResponse("failed to save control state"), nil
	}
	return &logical.Response{Data: map[string]any{"standby_revision": call.state.StandbyRevision, "epoch": call.state.Epoch}}, nil
}

// applyControl applies the control-plane overrides to the effective policy:
// the standby keys after a switch, lowered windows and removed treasury
// addresses. Revoked policy-server keys make every approval fail.
func applyControl(policy *effectivePolicy, state controlState) error {
	if policy.bundle == nil {
		return nil
	}
	bundle := *policy.bundle
	if state.StandbyRevision == bundle.Revision && bundle.Control.StandbyKeys != nil {
		keys := bundle.Control.StandbyKeys
		policy.cfg.RiskAssessmentPublicKey = keys.RiskAssessmentPublicKey
		policy.cfg.PolicyDecisionPublicKey = keys.PolicyDecisionPublicKey
		policy.cfg.AdminApprovalPublicKey = keys.AdminApprovalPublicKey
		policy.cfg.RiskApprovalPublicKey = keys.RiskApprovalPublicKey
	} else if state.PSKeysRevoked {
		return fmt.Errorf("policy-server keys are revoked; switch to the standby keys")
	}
	if state.LoweredWindows != nil {
		bundle.WithdrawalWindows = *state.LoweredWindows
	}
	if len(state.RemovedTreasury) > 0 {
		treasury := map[string][]string{}
		for network, addresses := range bundle.TreasuryDestinations {
			for _, address := range addresses {
				if !slices.Contains(state.RemovedTreasury[network], address) {
					treasury[network] = append(treasury[network], address)
				}
			}
		}
		bundle.TreasuryDestinations = treasury
	}
	policy.bundle = &bundle
	return nil
}

// periodicClockGuard compares wall and monotonic time between ticks and
// pauses every tenant with an engaged control plane on a jump; at the first
// tick after start it pauses when the wall clock is behind the last seen.
func (b *evmBackend) periodicClockGuard(ctx context.Context, storage logical.Storage, monoDelta time.Duration, first bool) error {
	now := b.clock.Now()
	last, err := b.loadClockGuard(ctx, storage)
	if err != nil {
		return err
	}
	reason := ""
	switch {
	case first && !last.IsZero() && now.Before(last.Add(-clockBehindLimit)):
		reason = "clock is behind the last time the plugin saw"
	case !first && !last.IsZero():
		if drift := now.Sub(last) - monoDelta; drift > clockDriftLimit || drift < -clockDriftLimit {
			reason = "wall clock jumped against monotonic time"
		}
	}
	if reason != "" {
		tenants, err := storage.List(ctx, controlTenantIndexPrefix)
		if err != nil {
			return err
		}
		for _, tenantID := range tenants {
			if err := b.pauseForClock(ctx, storage, tenantID, reason); err != nil {
				return err
			}
		}
		return nil
	}
	return b.saveClockGuard(ctx, storage, now)
}

func (b *evmBackend) pauseForClock(ctx context.Context, storage logical.Storage, tenantID, reason string) error {
	b.signMu.Lock()
	defer b.signMu.Unlock()
	state, err := b.getControlState(ctx, storage, tenantID)
	if err != nil {
		return err
	}
	if b.pause(&state, "", reason) {
		b.Logger().Error("signing paused by the clock guard", "tenant_id", tenantID, "reason", reason)
		b.recordSecurityEvent(ctx, storage, tenantID, "clock", reason)
		return putControlState(ctx, storage, tenantID, state)
	}
	return nil
}

func (b *evmBackend) loadClockGuard(ctx context.Context, storage logical.Storage) (time.Time, error) {
	entry, err := storage.Get(ctx, clockGuardKey)
	if err != nil || entry == nil {
		return time.Time{}, err
	}
	var last time.Time
	return last, last.UnmarshalText(entry.Value)
}

func (b *evmBackend) saveClockGuard(ctx context.Context, storage logical.Storage, now time.Time) error {
	text, err := now.MarshalText()
	if err != nil {
		return err
	}
	return storage.Put(ctx, &logical.StorageEntry{Key: clockGuardKey, Value: text})
}

// securityEvent is a fact the policy server may pause a tenant on.
type securityEvent struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	Detail string    `json:"detail"`
}

const maxSecurityEvents = 1000

func securityEventsKey(tenantID string) string { return tenantStorageKey(tenantID, "security-events") }

func (b *evmBackend) recordSecurityEvent(ctx context.Context, storage logical.Storage, tenantID, kind, detail string) {
	var events []securityEvent
	if entry, err := storage.Get(ctx, securityEventsKey(tenantID)); err == nil && entry != nil {
		_ = json.Unmarshal(entry.Value, &events)
	}
	events = append(events, securityEvent{At: b.clock.Now(), Kind: kind, Detail: detail})
	if len(events) > maxSecurityEvents {
		events = events[len(events)-maxSecurityEvents:]
	}
	payload, err := json.Marshal(events)
	if err == nil {
		err = storage.Put(ctx, &logical.StorageEntry{Key: securityEventsKey(tenantID), Value: payload, SealWrap: true})
	}
	if err != nil {
		b.Logger().Error("failed to record security event", "tenant_id", tenantID, "kind", kind, "error", err)
	}
	b.Logger().Warn("security event", "tenant_id", tenantID, "kind", kind, "detail", detail)
}

func (b *evmBackend) pathSecurityEvents(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	tenantID := data.Get("tenant_id").(string)
	if !tenantIDPattern.MatchString(tenantID) {
		return logical.ErrorResponse("tenant_id must be a canonical UUID"), nil
	}
	var events []securityEvent
	if entry, err := req.Storage.Get(ctx, securityEventsKey(tenantID)); err != nil {
		return logical.ErrorResponse("security events unavailable"), nil
	} else if entry != nil {
		if err := json.Unmarshal(entry.Value, &events); err != nil {
			return logical.ErrorResponse("security events unavailable"), nil
		}
	}
	return &logical.Response{Data: map[string]any{"events": events}}, nil
}

// pathWalletsInventory lists the addresses the plugin derived for a tenant,
// so observers can match every outgoing transfer to a decision. It reads the
// derivation records, which hold no private key.
func (b *evmBackend) pathWalletsInventory(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	tenantID := data.Get("tenant_id").(string)
	if !tenantIDPattern.MatchString(tenantID) {
		return logical.ErrorResponse("tenant_id must be a canonical UUID"), nil
	}
	prefix := tenantStorageKey(tenantID, "derivations") + "/"
	networks, err := req.Storage.List(ctx, prefix)
	if err != nil {
		return logical.ErrorResponse("inventory unavailable"), nil
	}
	wallets := []map[string]string{}
	for _, network := range networks {
		paths, err := req.Storage.List(ctx, prefix+network)
		if err != nil {
			return logical.ErrorResponse("inventory unavailable"), nil
		}
		for _, path := range paths {
			entry, err := req.Storage.Get(ctx, prefix+network+path)
			if err != nil || entry == nil {
				continue
			}
			var record map[string]string
			if json.Unmarshal(entry.Value, &record) != nil || record["tenant_id"] != tenantID {
				continue
			}
			wallets = append(wallets, map[string]string{"network": record["chain_id"], "address": record["address"], "derivation_path": record["derivation_path"]})
		}
	}
	slices.SortFunc(wallets, func(a, b map[string]string) int {
		return strings.Compare(a["network"]+a["address"], b["network"]+b["address"])
	})
	return &logical.Response{Data: map[string]any{"wallets": wallets}}, nil
}
