import { expect, test } from "@playwright/test"
import type { useDocumentBatchActions } from "../../hooks/useDocumentBatchActions"
import type { createDocumentApi } from "../../lib/api"
import { allowsDocumentBatchAction, hasDocumentCapability } from "../../lib/document-capabilities"
import type { DocumentCapabilities } from "../../types/metadata"

const partial = (flags: Partial<DocumentCapabilities>): DocumentCapabilities => flags as DocumentCapabilities

test("document operations require an explicit true for the requested capability", () => {
  expect(hasDocumentCapability(undefined, "create")).toBe(false)
  expect(hasDocumentCapability(partial({ create: false }), "create")).toBe(false)
  const capabilities = partial({ create: true })
  expect(hasDocumentCapability(capabilities, "create")).toBe(true)
  expect(hasDocumentCapability(capabilities, "update")).toBe(false)
  expect(hasDocumentCapability(capabilities, "setDeletionMark")).toBe(false)
})

test("each batch action needs the operation and the route for the current selection", () => {
  const cases = [
    ["post", "post"], ["unpost", "unpost"],
    ["setDeletionMark", "setDeletionMark"], ["clearDeletionMark", "setDeletionMark"],
  ] as const
  for (const [action, operation] of cases) {
    for (const route of ["batchAction", "batchActionByFilter"] as const) {
      const otherRoute = route === "batchAction" ? "batchActionByFilter" : "batchAction"
      expect(allowsDocumentBatchAction(partial({ [operation]: true, [otherRoute]: true }), route, action)).toBe(false)
      expect(allowsDocumentBatchAction(partial({ [operation]: true, [route]: false }), route, action)).toBe(false)
      expect(allowsDocumentBatchAction(partial({ [route]: true }), route, action)).toBe(false)
      expect(allowsDocumentBatchAction(partial({ [route]: true, [operation]: false }), route, action)).toBe(false)
      expect(allowsDocumentBatchAction(partial({ [route]: true, [operation]: true }), route, action)).toBe(true)
    }
  }
})

// @ts-expect-error Filter batches have no JSON client on the factory.
export type FactoryFilterBatch = ReturnType<typeof createDocumentApi>["batchActionByFilter"]
// @ts-expect-error The batch hook has no JSON method for filter batches.
export type HookFilterBatch = NonNullable<Parameters<typeof useDocumentBatchActions>[0]["api"]>["batchActionByFilter"]
