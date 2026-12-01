package backend

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"vault-plugin-secrets-evm/internal/evm"
	"vault-plugin-secrets-evm/internal/json"

	"github.com/hashicorp/vault/sdk/framework"
	"github.com/hashicorp/vault/sdk/logical"
)

func pathSign(b *evmBackend) []*framework.Path {
	return []*framework.Path{{
		Pattern: "tenants/" + framework.GenericNameRegex("tenant_id") + "/tx/sign",
		Fields: map[string]*framework.FieldSchema{
			"tenant_id":         {Type: framework.TypeString},
			"authorization_jws": {Type: framework.TypeString, Required: true},
			"approval_bundle":   {Type: framework.TypeMap},
			"unsigned_envelope": {Type: framework.TypeMap, Required: true},
		},
		Operations: map[logical.Operation]framework.OperationHandler{
			logical.UpdateOperation: &framework.PathOperation{Callback: b.pathSignEVMTransaction},
		},
		HelpSynopsis: "Signs one policy-authorized EIP-1559 transaction",
	}}
}

func (b *evmBackend) pathSignEVMTransaction(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	tenantID := strings.TrimSpace(data.Get("tenant_id").(string))
	if !tenantIDPattern.MatchString(tenantID) {
		return logical.ErrorResponse("tenant_id must be a canonical UUID"), nil
	}
	authorizationJWS := data.Get("authorization_jws").(string)
	envelope, err := decodeUnsignedEnvelope(data.Get("unsigned_envelope"))
	if err != nil {
		return logical.ErrorResponse("invalid unsigned_envelope: %v", err), nil
	}
	approval, err := decodeApprovalBundle(data.Get("approval_bundle"))
	if err != nil {
		return logical.ErrorResponse("invalid approval_bundle: %v", err), nil
	}
	effective, err := b.effectivePolicy(ctx, req.Storage, tenantID)
	if err != nil {
		return logical.ErrorResponse("signing policy unavailable: %v", err), nil
	}
	cfg := effective.cfg
	kid, err := evm.AuthorizationJWSKeyID(authorizationJWS)
	if err != nil {
		return logical.ErrorResponse("invalid authorization: %v", err), nil
	}
	authorizationKey, err := cfg.authorizationPublicKey(tenantID, kid)
	if err != nil {
		return logical.ErrorResponse("invalid authorization: %v", err), nil
	}
	auth, err := evm.VerifyAuthorizationJWS(authorizationJWS, authorizationKey)
	if err != nil || auth.TenantID != tenantID || auth.UnsignedFingerprint != envelope.UnsignedFingerprint {
		b.recordSecurityEvent(ctx, req.Storage, tenantID, "authorization_rejected", "authorization does not verify or does not match tenant or envelope")
		return logical.ErrorResponse("authorization does not match tenant or envelope"), nil
	}
	if auth.AssetStandard == evm.AssetStandardNative && auth.ContractAddress != "" {
		return logical.ErrorResponse("native authorization must not specify a contract"), nil
	}
	if !evm.IsOutflow(auth.Purpose) && !approvalBundleEmpty(approval) {
		return logical.ErrorResponse("approval bundle is not allowed for %s", auth.Purpose), nil
	}
	if auth.Purpose == "sweep" {
		if err := b.validateSweepDestination(ctx, req.Storage, tenantID, auth.NetworkIdentifier, auth.DestinationAddress); err != nil {
			return logical.ErrorResponse("sweep policy denied transaction: %v", err), nil
		}
	}
	if auth.Purpose == "native_funding" {
		if err := requireDerivedTenantWallet(ctx, req.Storage, tenantID, auth.NetworkIdentifier, auth.DestinationAddress); err != nil {
			return logical.ErrorResponse("native funding destination is not a managed tenant wallet"), nil
		}
	}
	if auth.Purpose == "treasury_withdrawal" || auth.Purpose == evm.PurposeRefund {
		if managed, err := req.Storage.Get(ctx, walletStorageKey(tenantID, auth.DestinationAddress)); err != nil {
			return logical.ErrorResponse("internal error"), nil
		} else if managed != nil {
			return logical.ErrorResponse("treasury withdrawal destination must be external to managed custody"), nil
		}
		if auth.Purpose == "treasury_withdrawal" && effective.bundle != nil && !slices.Contains(effective.bundle.TreasuryDestinations[auth.NetworkIdentifier], auth.DestinationAddress) {
			return logical.ErrorResponse("treasury destination is not in the policy bundle"), nil
		}
	}
	approvalKeys, err := cfg.approvalPublicKeys()
	if err != nil {
		return logical.ErrorResponse("approval verification keys are unavailable"), nil
	}
	if effective.bundle != nil && effective.bundle.Control.RequireApproverAssertion {
		approvalKeys.Approvers = &evm.ApproverTrust{Control: effective.bundle.Control, Revoked: effective.revoked}
	}
	intentDigest := ""
	if evm.IsOutflow(auth.Purpose) {
		intentDigest, err = evm.ValidateApprovalBundleAndGetIntentDigest(approval, approvalKeys, auth, b.clock.Now())
		if err != nil {
			b.recordSecurityEvent(ctx, req.Storage, tenantID, "approval_rejected", err.Error())
			return logical.ErrorResponse("approval bundle denied transaction: %v", err), nil
		}
		// With an active bundle only its own approval policy is accepted; an
		// older or laxer policy signed by the same offline key is not.
		if required, err := effective.approvalPolicyDigest(); err != nil {
			return logical.ErrorResponse("policy bundle approval policy is invalid"), nil
		} else if required != "" {
			if presented, err := evm.IntentJWSPayloadDigest(approval.PolicyBundleJWS); err != nil || presented != required {
				return logical.ErrorResponse("approval policy is not the one in the active policy bundle"), nil
			}
		}
	}

	b.signMu.Lock()
	defer b.signMu.Unlock()
	// While paused or not reconciled since start, nothing leaves the plugin,
	// not even an already signed transaction.
	if err := b.signingGate(ctx, req.Storage, tenantID, auth.NetworkIdentifier, effective); err != nil {
		return logical.ErrorResponse("%v", err), nil
	}
	respond := func(signedAuth evm.SigningAuthorization, signed evm.SignedEnvelope, reused bool) *logical.Response {
		data := auditFields(signedAuth, intentDigest, signed.TxHash, reused, effective)
		data["signed_envelope"] = signed
		return &logical.Response{Data: data}
	}
	if chain, ok := effective.transactionPolicy.Chains[auth.NetworkIdentifier]; !ok {
		return logical.ErrorResponse("chain ID is not allowlisted"), nil
	} else if !chain.Testnet {
		// P001 I10: on a mainnet chain every signature needs the trusted
		// custody registry.
		custody, err := b.getMerchantCustodyConfig(ctx, req.Storage, tenantID)
		if err != nil || !slices.Contains(custody.EnforcedNetworks, auth.NetworkIdentifier) {
			return logical.ErrorResponse("merchant custody is mandatory on mainnet chain %s", auth.NetworkIdentifier), nil
		}
	}
	if err := b.validateMerchantCustody(ctx, req.Storage, tenantID, auth.NetworkIdentifier, auth.Purpose, auth.SourceAddress, auth.DestinationAddress, auth.MerchantID); err != nil {
		return logical.ErrorResponse("merchant custody denied transaction: %v", err), nil
	}
	if existing, err := readSignature(ctx, req.Storage, tenantID, auth.AuthorizationID); err != nil {
		return logical.ErrorResponse("internal error"), nil
	} else if existing != nil {
		if existing.UnsignedFingerprint != auth.UnsignedFingerprint {
			return logical.ErrorResponse("authorization already signed a different envelope"), nil
		}
		return respond(auth, existing.Signed, true), nil
	}

	walletEntry, err := req.Storage.Get(ctx, walletStorageKey(tenantID, auth.SourceAddress))
	if err != nil || walletEntry == nil {
		return logical.ErrorResponse("authorized source wallet is unavailable"), nil
	}
	var wallet map[string]string
	if json.Unmarshal(walletEntry.Value, &wallet) != nil || wallet["tenant_id"] != tenantID || wallet["chain_id"] != auth.NetworkIdentifier || wallet["vault_key_id"] != auth.VaultKeyID || wallet["private_key"] == "" {
		return logical.ErrorResponse("source wallet ownership mismatch"), nil
	}

	semanticDigest, err := transactionSemanticDigest(auth, envelope)
	if err != nil {
		return logical.ErrorResponse("invalid transaction semantics: %v", err), nil
	}
	intentKey := tenantStorageKey(tenantID, "business-intents", safeStoragePart(auth.Purpose), safeStoragePart(auth.BasisType), safeStoragePart(auth.BasisID), safeStoragePart(strconv.Itoa(auth.Attempt)))
	if auth.BasisType == "CryptoAMLWithdrawalLine" {
		intentKey = tenantStorageKey(tenantID, "approval-source-lines", safeStoragePart(auth.BasisID))
	}
	if intentDigest != "" && auth.BasisType != "CryptoAMLWithdrawalLine" {
		intentKey = tenantStorageKey(tenantID, "approval-intents", safeStoragePart(intentDigest))
	}
	if reused, err := checkReplacementIntent(ctx, req.Storage, intentKey, auth, semanticDigest, intentDigest); err != nil {
		return logical.ErrorResponse("replacement policy denied transaction: %v", err), nil
	} else if reused != nil {
		return respond(auth, *reused, true), nil
	}
	allowed := make(map[string]bool, len(cfg.AllowedChainIDs))
	for _, chainID := range cfg.AllowedChainIDs {
		allowed[chainID] = true
	}
	now := b.clock.Now()
	signed, verified, err := evm.SignAuthorizedTransaction(wallet["private_key"], authorizationKey, authorizationJWS, approval, approvalKeys,
		envelope, now, wallet["vault_key_id"], tenantID, allowed)
	if err != nil {
		b.recordSecurityEvent(ctx, req.Storage, tenantID, "signature_rejected", err.Error())
		return logical.ErrorResponse("failed to sign transaction: %v", err), nil
	}
	maxFee, err := evm.CheckTransaction(envelope.Payload, verified, effective.transactionPolicy)
	if err != nil {
		return logical.ErrorResponse("transaction policy denied transaction: %v", err), nil
	}
	// A replacement generation re-uses the nonce, so only one generation can
	// land: the window takes the increase over the fee already counted.
	counted, replacing, err := countedReplacementFee(ctx, req.Storage, intentKey)
	if err != nil {
		return logical.ErrorResponse("internal error"), nil
	}
	// The amount leaves once whatever the generation: only the first
	// signature of a business intent goes into the withdrawal windows.
	if !replacing && effective.bundle != nil && evm.IsOutflow(verified.Purpose) {
		token, ok := effective.bundle.WithdrawalWindows.Window(verified.NetworkIdentifier, verified.AssetStandard, verified.ContractAddress)
		if !ok {
			return logical.ErrorResponse("token has no withdrawal window in the policy bundle"), nil
		}
		if err := reserveWithdrawal(ctx, req.Storage, tenantID, effective.bundle.WithdrawalWindows, token, verified.AmountMinorUnits, verified.Purpose == evm.PurposeRefund, now); err != nil {
			return logical.ErrorResponse("withdrawal policy denied transaction: %v", err), nil
		}
	}
	if err := reserveFee(ctx, req.Storage, tenantID, effective.transactionPolicy, max(0, maxFee-counted), now); err != nil {
		return logical.ErrorResponse("fee policy denied transaction: %v", err), nil
	}
	if err := commitReplacementIntent(ctx, req.Storage, intentKey, verified, semanticDigest, intentDigest, signed, max(counted, maxFee)); err != nil {
		return logical.ErrorResponse("failed to persist replacement intent record"), nil
	}
	record := signatureRecord{UnsignedFingerprint: verified.UnsignedFingerprint, Signed: signed}
	encoded, _ := json.Marshal(record)
	if err := req.Storage.Put(ctx, &logical.StorageEntry{Key: signatureStorageKey(tenantID, verified.AuthorizationID), Value: encoded, SealWrap: true}); err != nil {
		return logical.ErrorResponse("failed to persist signature record"), nil
	}
	return respond(verified, signed, false), nil
}

type signatureRecord struct {
	UnsignedFingerprint string             `json:"unsigned_fingerprint"`
	Signed              evm.SignedEnvelope `json:"signed"`
}

type replacementIntentRecord struct {
	SemanticDigest      string             `json:"semantic_digest"`
	IntentDigest        string             `json:"intent_digest,omitempty"`
	Nonce               string             `json:"nonce"`
	MaxGeneration       int                `json:"max_generation"`
	AuthorizationID     string             `json:"authorization_id"`
	UnsignedFingerprint string             `json:"unsigned_fingerprint"`
	Signed              evm.SignedEnvelope `json:"signed"`
	// CountedFeeWei is the largest maximum fee of any signed generation, the
	// amount already charged to the tenant fee window for this nonce.
	CountedFeeWei int64 `json:"counted_fee_wei,omitempty"`
}

// countedReplacementFee returns the fee already charged for this business
// intent and whether an earlier generation was signed.
func countedReplacementFee(ctx context.Context, storage logical.Storage, key string) (int64, bool, error) {
	entry, err := storage.Get(ctx, key)
	if err != nil || entry == nil {
		return 0, false, err
	}
	var record replacementIntentRecord
	if err := json.Unmarshal(entry.Value, &record); err != nil {
		return 0, false, err
	}
	return record.CountedFeeWei, true, nil
}

func checkReplacementIntent(ctx context.Context, storage logical.Storage, key string, auth evm.SigningAuthorization, semanticDigest, intentDigest string) (*evm.SignedEnvelope, error) {
	entry, err := storage.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		if auth.Generation != 1 {
			return nil, fmt.Errorf("first signed generation must be 1")
		}
		return nil, nil
	}
	var record replacementIntentRecord
	if json.Unmarshal(entry.Value, &record) != nil || record.SemanticDigest != semanticDigest || record.IntentDigest != intentDigest || record.Nonce != auth.NetworkSequence {
		return nil, fmt.Errorf("business intent, approval, or nonce changed")
	}
	if auth.Generation == record.MaxGeneration && auth.AuthorizationID == record.AuthorizationID && auth.UnsignedFingerprint == record.UnsignedFingerprint && record.Signed.TxHash != "" {
		return &record.Signed, nil
	}
	if auth.Generation != record.MaxGeneration+1 {
		return nil, fmt.Errorf("generation must be consecutive")
	}
	return nil, nil
}

func commitReplacementIntent(ctx context.Context, storage logical.Storage, key string, auth evm.SigningAuthorization, semanticDigest, intentDigest string, signed evm.SignedEnvelope, countedFeeWei int64) error {
	if reused, err := checkReplacementIntent(ctx, storage, key, auth, semanticDigest, intentDigest); err != nil {
		return err
	} else if reused != nil {
		return nil
	}
	record := replacementIntentRecord{SemanticDigest: semanticDigest, IntentDigest: intentDigest, Nonce: auth.NetworkSequence,
		MaxGeneration: auth.Generation, AuthorizationID: auth.AuthorizationID, UnsignedFingerprint: auth.UnsignedFingerprint, Signed: signed,
		CountedFeeWei: countedFeeWei}
	payload, _ := json.Marshal(record)
	return storage.Put(ctx, &logical.StorageEntry{Key: key, Value: payload, SealWrap: true})
}

func transactionSemanticDigest(auth evm.SigningAuthorization, envelope evm.UnsignedEnvelope) (string, error) {
	semantic := struct {
		NetworkID, NetworkCode, ChainID, Source, Destination, Standard, Contract, Amount, Nonce, To, Value, Data string
		GasLimit                                                                                                 uint64
	}{auth.NetworkID, auth.NetworkCode, auth.NetworkIdentifier, auth.SourceAddress, auth.DestinationAddress, auth.AssetStandard, auth.ContractAddress, auth.AmountMinorUnits.String(), auth.NetworkSequence,
		envelope.Payload.To, envelope.Payload.ValueWei, envelope.Payload.Data, envelope.Payload.GasLimit}
	payload, err := json.Marshal(semantic)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func readSignature(ctx context.Context, storage logical.Storage, tenantID, authorizationID string) (*signatureRecord, error) {
	entry, err := storage.Get(ctx, signatureStorageKey(tenantID, authorizationID))
	if err != nil || entry == nil {
		return nil, err
	}
	var record signatureRecord
	if err := json.Unmarshal(entry.Value, &record); err != nil {
		return nil, err
	}
	return &record, nil
}

// auditFields are the non-secret response fields Vault writes unhashed to
// the audit log (audit-non-hmac-response-keys), so the independent alerter
// in D_audit can count signatures itself (P001 I9). usd_cents uses the
// bundle's conservative token price rounded up, as the plugin windows do.
func auditFields(auth evm.SigningAuthorization, intentDigest, txID string, reused bool, policy effectivePolicy) map[string]any {
	cents := int64(0)
	if policy.bundle != nil {
		if token, ok := policy.bundle.WithdrawalWindows.Window(auth.NetworkIdentifier, auth.AssetStandard, auth.ContractAddress); ok {
			cents, _ = token.USDCents(auth.AmountMinorUnits)
		}
	}
	return map[string]any{
		"tx_id": txID, "authorization_id": auth.AuthorizationID, "intent_digest": intentDigest,
		"basis_type": auth.BasisType, "basis_id": auth.BasisID, "purpose": auth.Purpose,
		"amount_minor_units": auth.AmountMinorUnits.String(), "usd_cents": cents, "network": auth.NetworkIdentifier,
		"contract_address": auth.ContractAddress, "destination_address": auth.DestinationAddress,
		"reused": reused, "generation": auth.Generation,
	}
}

func decodeUnsignedEnvelope(raw any) (evm.UnsignedEnvelope, error) {
	var envelope evm.UnsignedEnvelope
	payload, err := json.Marshal(raw)
	if err != nil {
		return envelope, err
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return envelope, err
	}
	return envelope, evm.ValidateUnsignedEnvelope(envelope)
}

func decodeApprovalBundle(raw any) (evm.ApprovalBundle, error) {
	var bundle evm.ApprovalBundle
	if raw == nil {
		return bundle, nil
	}
	payload, err := json.Marshal(raw)
	if err != nil || string(payload) == "null" {
		return bundle, err
	}
	return bundle, json.Unmarshal(payload, &bundle)
}

func approvalBundleEmpty(bundle evm.ApprovalBundle) bool {
	return bundle.PolicyBundleJWS == "" && bundle.IntentJWS == "" && bundle.RiskAssessmentJWS == "" && bundle.PolicyDecisionJWS == "" && len(bundle.Approvals) == 0
}
