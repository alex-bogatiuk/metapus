import type { BatchActionType } from "@/types/common"
import type { DocumentCapabilities } from "@/types/metadata"

export function hasDocumentCapability(
  capabilities: DocumentCapabilities | undefined,
  key: keyof DocumentCapabilities,
): boolean {
  return capabilities?.[key] === true
}

export function allowsDocumentBatchAction(
  capabilities: DocumentCapabilities | undefined,
  route: "batchAction" | "batchActionByFilter",
  action: BatchActionType,
): boolean {
  const operation = action === "clearDeletionMark" ? "setDeletionMark" : action
  return hasDocumentCapability(capabilities, route) && hasDocumentCapability(capabilities, operation)
}
