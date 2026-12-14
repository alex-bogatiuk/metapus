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

/** Currency reference with formatting metadata. */
export interface CurrencyRefDisplay {
  id: string
  name: string
  decimalPlaces: number
  symbol: string
}

/** Generic sort parameters stored in URL search params. */
export interface SortParams {
  column: string | null
  direction: SortDirection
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
  /** Total count. null means COUNT was skipped (skipCount=true or cursor navigation). */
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
  /** Skip COUNT(*) for performance. Frontend sets this to skip expensive count on sort-only changes. */
  skipCount?: boolean
}

// ── Base entity fields ──────────────────────────────────────────────────

/** Fields common to all catalog/document responses (mirrors BaseResponse). */
export interface BaseEntity {
  id: string
  createdAt: string
  updatedAt: string
}

/** Fields common to all catalog entity responses (mirrors CatalogResponse). */
export interface BaseCatalogEntity extends BaseEntity {
  code: string
  name: string
  isFolder: boolean
  parentId: string | null
  deletionMark: boolean
}

/** Fields common to all document entity responses (mirrors DocumentResponse). */
export interface BaseDocumentEntity extends BaseEntity {
  number: string
  date: string
  posted: boolean
  deletionMark: boolean
}

// ── Polymorphic References ──────────────────────────────────────────────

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
export interface ResolvedRef {
  refType: string
  refId: string
  /** Human-readable presentation, e.g. "Инвойс ИНВ-00042 от 15.03.2026" */
  presentation: string
  /** Entity category: "catalog" or "document" */
  entityType: "catalog" | "document"
  number?: string
  date?: string
  posted?: boolean
  deletionMark?: boolean
  amount?: string | number
  currencyId?: string
  currencyCode?: string
  decimalPlaces?: number
  previewData?: Record<string, string>
}

/**
 * Found reference — a single incoming reference to a target entity.
 * Returned by POST /api/v1/system/find-references.
 */
export interface FoundReference {
  sourceEntityName: string
  sourceEntityType: "catalog" | "document"
  sourceField: string
  sourceId: string
  presentation: string
  /** The referencing object is itself marked for deletion. */
  deletionMark: boolean
  /** The referencing object is a posted document. */
  posted: boolean
}

/** Records of an information register that refer to the object in one field. */
export interface RegisterReference {
  registerKey: string
  registerLabel: string
  field: string
  fieldLabel: string
  count: number
}

// ── Delete Marked Objects ───────────────────────────────────────────────

/** Identifies one object by entity name and ID. */
export interface MarkedObjectRef {
  entityName: string
  entityId: string
}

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
export interface IncomingReference {
  sourceEntityName?: string
  sourceEntityType: "catalog" | "document" | "register" | "system"
  sourceId?: string
  sourceField: string
  presentation: string
  sourceMarked: boolean
  sourcePosted: boolean
  sourceStatus?: DeletionStatus
  count: number
}

/**
 * Marked object with its incoming references and planned status.
 * Returned by GET /system/marked-objects and POST /system/marked-objects/plan.
 */
export interface MarkedObject {
  entityName: string
  entityType: "catalog" | "document"
  entityId: string
  presentation: string
  status: DeletionStatus
  reason?: BlockReason
  blockedBy?: IncomingReference
  refCount: number
  liveRefCount: number
  references: IncomingReference[]
  referencesTruncated: boolean
}

export interface DeletionPlan {
  items: MarkedObject[]
  total: number
  selected: number
  deletable: number
  blocked: number
  /** An entity had more marked objects than one scan lists. */
  truncated: boolean
}

export type DeletionOutcome = "deleted" | "skipped" | "failed"

export interface DeletedObjectResult extends MarkedObjectRef {
  presentation: string
  outcome: DeletionOutcome
  reason?: BlockReason
  message?: string
}

export interface DeleteMarkedResult {
  deleted: number
  skipped: number
  errors: number
  items: DeletedObjectResult[]
}

// ── Related Documents ───────────────────────────────────────────────────

/**
 * A group of related documents of the same type (flat FK-references).
 * Returned by GET /api/v1/document/{type}/{id}/related-documents.
 */
export interface RelatedDocGroup {
  entityName: string           // e.g. "GoodsReceipt"
  entityType: "catalog" | "document"
  presentation: string         // e.g. "Платежи"
  routePrefix: string          // e.g. "goods-receipts"
  items: RelatedDocItem[]
  totalCount: number
}

/** A single related document in a group or tree node. */
export interface RelatedDocItem {
  id: string
  presentation: string         // e.g. "CI-00015  15.03.2026"
  number: string
  date: string
  posted: boolean
  deletionMark: boolean
  amount?: string
  currencyId?: string
  /** Resolved preview fields: label → value (e.g. "Мерчант" → "Магазин 1") */
  previewData?: Record<string, string>
}

/** A node in the document subordination tree. */
export interface RelatedDocTreeNode extends RelatedDocItem {
  entityName: string
  entityType: "document" | "catalog"
  routePrefix: string
  isCurrent: boolean
  children?: RelatedDocTreeNode[]
}

/** Response from GET /document/{type}/{id}/related-documents. */
export interface RelatedDocumentsResponse {
  /** Subordination tree (root = top-level document in the chain) */
  tree?: RelatedDocTreeNode
  /** FK-referenced documents NOT in the basis chain */
  flatGroups?: RelatedDocGroup[]
  /** Total documents across tree + flat groups */
  total: number
}

// ── Generic Movement Types ──────────────────────────────────────────────

/**
 * A generic representation of a movement in a register (accumulation or info).
 * Equivalent to entity.DocumentMovement on the backend.
 */
export interface DocumentMovement {
  registerName: string
  recordType: "receipt" | "expense"
  period: string
  columns: MovementColumnDef[]
  data: Record<string, string | number | boolean | null | MovementRefValue>
}

export interface MovementColumnDef {
  key: string
  label: string
  allowedRefTypes?: string[]
  type: "ref" | "typed_ref" | "amount" | "quantity" | "text"
  currencyRef?: string
}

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
export interface DocumentMovementsResponse {
  movements: DocumentMovement[]
  count: number
}

// ── Batch Operations ────────────────────────────────────────────────────

/** Action types for batch document operations. */
export type BatchActionType = "post" | "unpost" | "setDeletionMark" | "clearDeletionMark"

/** Per-item result from a batch operation. */
export interface BatchActionResult {
  id: string
  success: boolean
  code?: string
  error?: string
}

/** Response from POST /document/{type}/batch-action. */
export interface BatchActionResponse {
  results: BatchActionResult[]
  total: number
  success: number
  failed: number
}

/** Request for POST /document/{type}/batch-action-by-filter. */
export interface BatchActionByFilterRequest {
  /** JSON-encoded filter items matching the current list view. */
  filter: AdvancedFilterItem[]
  /** Action to perform on all matching documents. */
  action: BatchActionType
  /** IDs to exclude (user manually unchecked during virtual select all). */
  excludeIds?: string[]
  /** Whether to include deleted items (match current list view). */
  includeDeleted?: boolean
  /** Current sort order (for filter consistency). */
  orderBy?: string
  /** Current search text. */
  search?: string
}

/** SSE event emitted during streaming batch operations. */
export interface BatchProgressEvent {
  type: "started" | "progress" | "completed" | "cancelled"
  processed: number
  success: number
  failed: number
  total: number
}
