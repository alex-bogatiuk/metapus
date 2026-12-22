import type {
  WalletPoolActivationPolicyResponse as WalletPoolActivationPolicy,
  WalletPoolPolicyResponse as WalletPoolPolicy,
} from "@/configuration/crypto/types/generated/http-contracts"

export type EditablePolicy = Pick<
  WalletPoolPolicy,
  | "enabled"
  | "lowWatermark"
  | "targetReady"
  | "maxTotalWallets"
  | "maxProvisionBatch"
  | "maxActiveInvoiceLeasesPerMerchant"
  | "maxPersistentAddressesPerMerchant"
  | "maxLeaseStartsPerMinutePerMerchant"
  | "minGlobalReadyReserve"
  | "retryAfterSeconds"
  | "addressReuseCooldownSeconds"
  | "maxWatcherLagSeconds"
  | "version"
> & { activation: WalletPoolActivationPolicy }

/** The unsaved edits of one pool, and the saved policy they were made on. */
export interface PoolDraft {
  base: EditablePolicy
  form: EditablePolicy
}

export function toEditable(policy: WalletPoolPolicy): EditablePolicy {
  return {
    enabled: policy.enabled,
    lowWatermark: policy.lowWatermark,
    targetReady: policy.targetReady,
    maxTotalWallets: policy.maxTotalWallets,
    maxProvisionBatch: policy.maxProvisionBatch,
    maxActiveInvoiceLeasesPerMerchant: policy.maxActiveInvoiceLeasesPerMerchant,
    maxPersistentAddressesPerMerchant: policy.maxPersistentAddressesPerMerchant,
    maxLeaseStartsPerMinutePerMerchant: policy.maxLeaseStartsPerMinutePerMerchant,
    minGlobalReadyReserve: policy.minGlobalReadyReserve,
    activation: policy.activation ?? {
      maxConcurrent: 0,
      reserveMinor: "0",
      minHotBalanceMinor: "0",
      dailyBudgetMinor: "0",
    },
    retryAfterSeconds: policy.retryAfterSeconds,
    addressReuseCooldownSeconds: policy.addressReuseCooldownSeconds ?? 0,
    maxWatcherLagSeconds: policy.maxWatcherLagSeconds ?? 0,
    version: policy.version,
  }
}

/** A draft whose values were all put back is no draft. */
export function pruneDraft(draft: PoolDraft | undefined): PoolDraft | undefined {
  return draft && JSON.stringify(draft.form) !== JSON.stringify(draft.base) ? draft : undefined
}

export function editDraft(
  draft: PoolDraft | undefined,
  policy: WalletPoolPolicy,
  patch: Partial<Omit<EditablePolicy, "version">>
): PoolDraft {
  const base = draft?.base ?? toEditable(policy)
  return { base, form: { ...(draft?.form ?? base), ...patch } }
}

/** The given values with those of the form that changed since it was sent. */
function withLaterEdits<T extends object>(values: T, form: T, sent: T): T {
  const later = Object.entries(form).filter(([key, value]) => value !== Reflect.get(sent, key))
  return { ...values, ...Object.fromEntries(later) }
}

/** What is left unsaved once the server has accepted the sent draft. */
export function draftAfterSave(
  draft: PoolDraft | undefined,
  sent: PoolDraft,
  saved: WalletPoolPolicy
): PoolDraft | undefined {
  // The tab was closed meanwhile, and maybe opened again with a draft of its own.
  if (!draft || draft.base !== sent.base) return draft
  const base = toEditable(saved)
  return pruneDraft({
    base,
    form: {
      ...withLaterEdits(base, draft.form, sent.form),
      activation: withLaterEdits(base.activation, draft.form.activation, sent.form.activation),
    },
  })
}
