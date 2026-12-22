import { expect, test } from "@playwright/test"
import { draftAfterSave, editDraft, pruneDraft } from "@/configuration/crypto/lib/wallet-pool-draft"
import type { WalletPoolPolicyResponse as WalletPoolPolicy } from "@/configuration/crypto/types/generated/http-contracts"

const policy: WalletPoolPolicy = {
  networkId: "n1", networkCode: "TRON", networkName: "TRON", chainFamily: "tron", nativeTokenSymbol: "TRX", nativeDecimals: 6,
  enabled: true, lowWatermark: 5, targetReady: 10, maxTotalWallets: 100, maxProvisionBatch: 5,
  maxActiveInvoiceLeasesPerMerchant: 10, maxPersistentAddressesPerMerchant: 10, maxLeaseStartsPerMinutePerMerchant: 5, minGlobalReadyReserve: 2,
  activation: { maxConcurrent: 1, reserveMinor: "10", minHotBalanceMinor: "20", dailyBudgetMinor: "30" },
  retryAfterSeconds: 30, addressReuseCooldownSeconds: 0, maxWatcherLagSeconds: 0,
  derivationNamespace: "pool", needsReview: false, version: 1, updatedAt: "", updatedBy: "admin",
}
const activation = { maxConcurrent: 1, reserveMinor: "10", minHotBalanceMinor: "20", dailyBudgetMinor: "30" }

test("a draft lasts until every value is put back", () => {
  const edited = editDraft(undefined, policy, { targetReady: 12 })
  expect(pruneDraft(edited)?.form).toMatchObject({ targetReady: 12, version: 1 })
  expect(pruneDraft(editDraft(edited, policy, { targetReady: 10 }))).toBeUndefined()
})

test("a draft stays on the policy it was started on", () => {
  const edited = editDraft(undefined, policy, { targetReady: 12 })
  const later = editDraft(edited, { ...policy, targetReady: 50, version: 2 }, { lowWatermark: 6 })
  expect(later.form).toMatchObject({ targetReady: 12, lowWatermark: 6, version: 1 })
})

test("a save leaves only the edits made since it was sent", () => {
  const sent = editDraft(undefined, policy, { targetReady: 12, activation: { ...activation, reserveMinor: "11" } })
  const saved = { ...policy, targetReady: 12, activation: { ...activation, reserveMinor: "11" }, version: 2 }
  expect(draftAfterSave(sent, sent, saved)).toBeUndefined()

  const during = editDraft(sent, policy, { targetReady: 10, activation: { ...sent.form.activation, dailyBudgetMinor: "31" } })
  const left = draftAfterSave(during, sent, saved)
  expect(left?.form).toMatchObject({ targetReady: 10, version: 2, activation: { reserveMinor: "11", dailyBudgetMinor: "31" } })
})

test("a save does not touch the draft of a tab opened again meanwhile", () => {
  const sent = editDraft(undefined, policy, { targetReady: 12 })
  const saved = { ...policy, targetReady: 12, version: 2 }
  expect(draftAfterSave(undefined, sent, saved)).toBeUndefined()
  const fresh = editDraft(undefined, policy, { lowWatermark: 6 })
  expect(draftAfterSave(fresh, sent, saved)).toBe(fresh)
})
