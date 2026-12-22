import type * as Wire from "@/types/generated/http-contracts"
import type { JsonValue } from "@/lib/json-value"

/**
 * Common / cross-cutting types used across the frontend.
 * Mirrors: internal/infrastructure/http/v1/dto/common.go
 */

/** Sort direction for list views. */
export type SortDirection = "asc" | "desc"

/** Lightweight display representation of a referenced catalog entity. */
export interface RefDisplay {
  id: string
  name: string
  code?: string
}

// ── Pagination ──────────────────────────────────────────────────────────

/** Comparison operator for advanced filters (mirrors backend filter.ComparisonType). */
export type ComparisonOperator =
  | "eq" | "neq" | "lt" | "lte" | "gt" | "gte"
  | "in" | "nin" | "contains" | "ncontains"
  | "null" | "not_null"
  | "in_hierarchy" | "nin_hierarchy"
  | "between"

/** Single advanced filter item sent to the backend as part of ?filter= JSON. */
export interface AdvancedFilterItem {
  field: string
  fieldType?: string
  operator: ComparisonOperator
  value?: JsonValue
}

/** Cursor-paginated list response envelope from the API. */
export interface CursorListResponse<T> {
  items: T[]
  nextCursor?: string
  prevCursor?: string
  hasMore: boolean
  hasPrev: boolean
  targetIndex?: number
  /** Total count. null means a count was skipped or is unavailable under the read policy. */
  totalCount: number | null
}

/** Query parameters for cursor-paginated list endpoints. */
export interface CursorListParams {
  limit?: number
  search?: string
  orderBy?: string
  /** Include soft-deleted (deletion-marked) items */
  includeDeleted?: boolean
  /** Advanced filters — serialized as JSON in ?filter= query param */
  filter?: AdvancedFilterItem[]
  /** Opaque cursor — load items AFTER this cursor (scroll down) */
  after?: string
  /** Opaque cursor — load items BEFORE this cursor (scroll up) */
  before?: string
  /** Target ID — teleport to this item in the list */
  around?: string
  /** Skip COUNT(*) for performance. Tables and pickers request exact totals separately. */
  skipCount?: boolean
  /** Public list-row JSON keys to project on the server (?fields=a,b,c). */
  fields?: readonly string[]
}

/**
 * Universal polymorphic reference (mirrors entity.TypedRef).
 * Like 1C's "ОписаниеТипов" / "СоставнойТипДанных" or ERPNext's "Dynamic Link".
 *
 * Works with both documents and catalogs:
 * - Document ref: { refType: "GoodsReceipt", refId: "uuid" }
 * - Catalog ref:  { refType: "Counterparty", refId: "uuid" }
 *
 * Used in table parts where a line may reference different entity types
 * (e.g. a bank statement line referencing CashReceipt or CashPayment).
 */
export interface TypedRef {
  /** Entity type name from metadata registry (e.g. "GoodsReceipt", "Counterparty") */
  refType: string
  /** UUID of the referenced entity */
  refId: string
}

/**
 * Resolved presentation of a TypedRef.
 * Returned by POST /api/v1/resolve-refs endpoint.
 */
export type ResolvedRef = import("zod").infer<typeof import("@/lib/schemas/references").resolvedRefSchema>

/**
 * Found reference — a single incoming reference to a target entity.
 * Returned by POST /api/v1/system/find-references.
 */
export type FoundReference = Wire.DomainFoundReference & { sourceEntityType: "catalog" | "document" }

/** Records of an information register that refer to the object in one field. */
export type RegisterReference = Wire.DomainRegisterReference

// ── Delete Marked Objects ───────────────────────────────────────────────

/** Identifies one object by entity name and ID. */
export type MarkedObjectRef = Wire.DomainMarkedObjectRefInput

/**
 * Planned status of a marked object:
 * - ready: nothing references it;
 * - withGroup: only objects deleted in the same run reference it;
 * - blocked: something that stays references it;
 * - excluded: marked, but not selected.
 */
export type DeletionStatus = "ready" | "withGroup" | "blocked" | "excluded"

/** Why a selected object cannot be deleted. */
export type BlockReason = "liveReference" | "notSelected" | "chain" | "cycle"

/** One object (or, for system tables, a group of rows) referencing a marked object. */
export type IncomingReference = Wire.DomainIncomingReference & {
  sourceEntityType: "catalog" | "document" | "register" | "settings" | "system"
  sourceStatus?: DeletionStatus
}

/**
 * Marked object with its incoming references and planned status.
 * Returned by GET /system/marked-objects and POST /system/marked-objects/plan.
 */
export type MarkedObject = Omit<Wire.DomainMarkedObject, "blockedBy" | "references"> & {
  entityType: "catalog" | "document"
  status: DeletionStatus
  reason?: BlockReason
  blockedBy?: IncomingReference
  references: IncomingReference[]
}

export type DeletionPlan = Omit<Wire.MarkedObjectsResponse, "items"> & { items: MarkedObject[] }

export type DeletionOutcome = "deleted" | "skipped" | "failed"

export type DeletedObjectResult = Wire.DomainDeletedObjectResult & { outcome: DeletionOutcome; reason?: BlockReason }

export type DeleteMarkedResult = Omit<Wire.DeleteMarkedResponse, "items"> & { items: DeletedObjectResult[] }

// ── Related Documents ───────────────────────────────────────────────────

/**
 * A group of related documents of the same type (flat FK-references).
 * Returned by GET /api/v1/document/{type}/{id}/related-documents.
 */
export type RelatedDocGroup = Wire.DomainRelatedDocGroup & { entityType: "catalog" | "document" }

/** A single related document in a group or tree node. */
export type RelatedDocItem = Wire.DomainRelatedDocItem

/** A node in the document subordination tree. */
export type RelatedDocTreeNode = Omit<Wire.DomainRelatedDocTreeNode, "children"> & {
  entityType: "document" | "catalog"
  children?: RelatedDocTreeNode[]
}

/** Response from GET /document/{type}/{id}/related-documents. */
export type RelatedDocumentsResponse = Omit<Wire.RelatedDocumentsResponse, "tree" | "flatGroups"> & {
  tree?: RelatedDocTreeNode
  flatGroups?: RelatedDocGroup[]
}

// ── Generic Movement Types ──────────────────────────────────────────────

/**
 * A generic representation of a movement in a register (accumulation or info).
 * Equivalent to entity.DocumentMovement on the backend.
 */
export type DocumentMovement = Omit<Wire.EntityDocumentMovement, "columns" | "data"> & {
  recordType: "receipt" | "expense"
  columns: MovementColumnDef[]
  data: Record<string, string | number | boolean | null | MovementRefValue>
}

export type MovementColumnDef = Wire.EntityMovementColumnDef & { type: "ref" | "typed_ref" | "amount" | "quantity" | "text" | "date" }

export interface MovementRefValue {
  refId?: string
  refType?: string
  id: string
  name: string
  url?: string
  currencyCode?: string
  decimalPlaces?: number
}

/**
 * Response payload for fetching movements of a document.
 */
export type DocumentMovementsResponse = Omit<Wire.DocumentMovementsResponse, "movements"> & { movements: DocumentMovement[] }

// ── Batch Operations ────────────────────────────────────────────────────

/** Action types for batch document operations. */
export type BatchActionType = "post" | "unpost" | "setDeletionMark" | "clearDeletionMark"

/** Per-item result from a batch operation. */
export type BatchActionResult = Wire.BatchActionResult

/** Response from POST /document/{type}/batch-action. */
export type BatchActionResponse = Wire.BatchActionResponse

/** SSE event emitted during streaming batch operations. */
export interface BatchProgressEvent {
  type: "started" | "progress" | "completed" | "cancelled"
  processed: number
  success: number
  failed: number
  total: number
}
