"use client"

import { isSymbolField, scannerKey } from "@/lib/barcode-scan"
import { hasDocumentCapability } from "@/lib/document-capabilities"
import type { JsonObject } from "@/lib/json-value"

/**
 * AutoForm — metadata-driven form generator.
 *
 * Generates a form from the /api/v1/meta/:name endpoint.
 * Used as fallback when an entity has no custom formComponent registered
 * in the UIRegistry. Analogous to ERPNext's auto-rendered DocType forms.
 *
 * Field type → Component mapping:
 *   string     → <Input />
 *   boolean    → <Switch />
 *   reference  → <ReferenceField /> (combobox with search)
 *   date       → <Input type="date" />
 *   money      → checked text input of minor units
 *   integer    → <Input type="number" />
 *   number     → <Input type="number" />
 *   enum       → <Select />, or <ColorPicker /> for palette colours (widget "color")
 */

import React, { useEffect, useLayoutEffect, useState, useCallback, useRef } from "react"
import { z } from "zod"
import { usePathname, useRouter, useSearchParams } from "next/navigation"
import { api, apiFetch, ApiError, idempotencyHeaders } from "@/lib/api"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { ColorPicker } from "@/components/ui/color-picker"
import { Button } from "@/components/ui/button"
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { documentState } from "@/components/shared/document-state-icon"
import { FormToolbar } from "@/components/shared/form-toolbar"
import { ObjectFilesButton } from "@/components/shared/object-files"
import { CreateBasedOnButton } from "@/components/shared/create-based-on-button"
import { PrintMenuButton } from "@/components/shared/print-menu-button"
import { ReasonedDecisionDialog } from "@/components/shared/reasoned-decision-dialog"
import { decisionUnavailableReason, useReasonedDecision } from "@/hooks/useReasonedDecision"
import { Alert, AlertTitle, AlertDescription } from "@/components/ui/alert"
import { ScrollArea } from "@/components/ui/scroll-area"
import { CompoundReferenceField } from "@/components/shared/compound-reference-field"
import { typedRefValue } from "@/lib/schemas/entity-values"
import { ReferenceField, rememberReference } from "@/components/shared/reference-field"
import { UserPicker } from "@/components/shared/user-picker"
import { DatePicker } from "@/components/ui/date-picker"
import { DateTimePicker } from "@/components/ui/date-time-picker"
import { usePermissions } from "@/hooks/use-permissions"
import { calendarDay, parseWireDate } from "@/lib/calendar-date"
import { allowed, entityActionPermission, entityPostPermission, entityUpdatePermission } from "@/lib/navigation-access"
import { availableBasisTargets } from "@/lib/option-access"
import { useFieldMetadataRevision, useOptionAccess } from "@/stores/useOptionsStore"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { codePlaceholder } from "@/lib/catalog-code"
import { Save, ArchiveRestore, ArrowLeft, ArrowRightLeft, History, Network, RefreshCw, Trash2 } from "lucide-react"
import { FormSkeleton } from "@/components/shared/form-skeleton"
import { toast } from "sonner"
import { showApiError } from "@/components/shared/show-api-error"
import { useTabTitle } from "@/hooks/useTabTitle"
import { newRecordMark } from "@/lib/tab-utils"
import {
    REFERENCE_REQUESTS, REFERENCE_TOKEN, deliverReference, findReferenceRequest, moveReferenceState, requestReference, takeReference,
    type ReferenceTarget,
} from "@/lib/reference-create"
import { useFormValidation, type FieldRule } from "@/hooks/useFormValidation"
import { FieldError } from "@/components/ui/field"
import { useAutoFormDraft, AUTO_FORM_STATE_KEY } from "@/hooks/useAutoFormDraft"
import { REFERENCE_REQUEST_PARAM, tabIdForLocation } from "@/lib/tab-utils"
import { SubordinateSections } from "./subordinate-sections"
import { invalidateListPage } from "@/lib/entity-list-cache"
import { useTabStateStore } from "@/stores/useTabStateStore"
import { useTabsStore } from "@/stores/useTabsStore"
import { jsonObjectSchema, type JsonValue } from "@/lib/json-value"
import { isCurrentSession, getSessionGeneration } from "@/lib/auth-scope"
import { useCloseTab } from "@/hooks/useCloseTab"
import { useCoverMotion } from "@/hooks/useCoverMotion"
import { useHasTabCache, useTabState } from "@/hooks/useTabState"
import type { DocumentCapabilities, EntityActionDef } from "@/types/metadata"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { FOLDERS_ONLY } from "@/lib/group-tree"
import { buildCatalogFormPayload } from "@/lib/catalog-form-payload"
import { createTabStateKey } from "@/stores/useTabStateStore"
import { majorToMinor, minorUnitsSchema } from "@/lib/money"
import type { EntityMetadata, MetadataField, MetadataTablePart } from "@/lib/schemas/metadata"
import { isRow } from "@/lib/http-contracts"
import type { AdvancedFilterItem } from "@/types/common"
import { withReachableStatuses } from "@/lib/document-status"
import { formRequestErrorMessage } from "@/lib/form-request-error"
import { withDocumentDate, withFieldDefaults } from "@/lib/field-defaults"
import { SequenceStateAlert } from "@/components/shared/sequence-state-alert"
import { parseEntityValues } from "@/lib/schemas/entity-values"
import { formRequestFieldNames, formRequestParts, projectFormRequest, requireHTTPContract } from "@/lib/http-contracts"
import { displayValue, isWideField, isWritableField, planFormLayout } from "@/lib/form-layout"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { resolveRefEndpoint } from "@/lib/reference-endpoint"
import { basisChoiceQuery } from "@/lib/basis-choice"
import { fieldOwner, ownedByLine, ownerFilter, ownerHint, withoutOwned, type FieldOwner } from "@/lib/owner-field"
import { TablePartEditor } from "@/components/shared/table-part-editor"
import { LineInputError, checkRequiredCells, isEditableColumn, rowKey } from "@/lib/table-part-rows"
import { applyFormulas, formulaLabel, hasFormulas } from "@/lib/formula"
import { pickDocument } from "@/hooks/usePickColumns"
import { withoutSourceValues } from "@/lib/record-copy"
import { documentCurrencyField, loadBaseCurrency, useDocumentCurrency, type DocumentCurrency } from "@/hooks/useDocumentCurrency"
import { moneyText } from "@/lib/grid-paste"
import { cn } from "@/lib/utils"
import { formatSummaryNumber } from "@/lib/selection-summary"

// Set only for user edits. Reads and restored drafts already carry minor
// units in their own currency, even when the base currency resolves first.
const pendingMoneyScale = createTabStateKey<number | null>("autoFormPendingMoneyScale")

function editableMoney(field: MetadataField) {
    return field.type === "money" && !field.readOnly && !field.calc
}

function rescaleMoney(value: JsonValue, from: number, to: number): string {
    const minor = minorUnitsSchema.safeParse(String(value))
    if (!minor.success) return ""
    const factor = 10n ** BigInt(Math.abs(to - from))
    const amount = BigInt(minor.data)
    if (to < from && amount % factor !== 0n) return ""
    const scaled = to < from ? amount / factor : amount * factor
    return minorUnitsSchema.safeParse(String(scaled)).data ?? ""
}

const tabStateKeys = {
  creatingDocument: createTabStateKey<boolean>("autoFormCreatingDocument"),
  linesExpanded: createTabStateKey<boolean>("autoFormLinesExpanded"),
  "autoFormMeta": createTabStateKey<EntityMetaDef | null>("frontend/components/shared/auto-form.tsx:autoFormMeta"),
}


type FieldDef = MetadataField

/** The nil UUID: the server's empty reference. */
const NIL_ID = "00000000-0000-0000-0000-000000000000"
type EntityMetaDef = EntityMetadata

export interface DocumentActionsContext {
    id: string
    saved: JsonObject
    draft: JsonObject
    busy: boolean
    dirty: boolean
    currency: DocumentCurrency | null
    /** Adds rows to the parts of the draft in one step and shows the last of these parts. */
    appendRows?: (rows: Record<string, JsonObject[]>) => void
    /** Changes the rows of a part in the draft; absent when the form is read-only. */
    updateRows?: (part: string, change: (row: JsonObject) => JsonObject) => void
    postWith?: (changes: JsonObject) => void
    basedOn: { routePrefix: string; label: string; open: () => void }[]
}

export interface DraftActionsContext {
    id?: string
    draft: JsonObject
    dirty: boolean
    busy: boolean
    appendRows?: (rows: Record<string, JsonObject[]>) => void
    save: () => void
    reload: () => void
}

export interface AutoFormProps {
    /** Commands on editable drafts, including documents that have no ID yet. */
    renderDraftActions?: (context: DraftActionsContext) => React.ReactNode
    /** Document-specific commands share the form's save ticket and basis routes. */
    renderDocumentActions?: (context: DocumentActionsContext) => React.ReactNode
    /** Entity name for metadata lookup (e.g. "Vehicle", "Counterparty") */
    entityName: string
    /** Entity ID — undefined means "create new" */
    id?: string
    /** Entity type for API path construction */
    entityType: "catalog" | "document"
    /** Route prefix for API path (e.g. "vehicles", "counterparties") */
    routePrefix: string
    /**
     * Optional content rendered BELOW the auto-generated form fields.
     * Use for entity-specific extensions (e.g. API key management for a client account).
     */
    appendContent?: React.ReactNode
    /** Header values for a fresh draft only. Copies and restored drafts keep their own fields. */
    initialValues?: JsonObject
    /** Names of header fields, and "part.column" for a column of a table part. */
    hiddenFields?: readonly string[]
    readOnly?: boolean
    /**
     * Entity-specific input for a field; return undefined to keep the default.
     * Receives the whole draft for fields whose choices depend on other fields.
     */
    renderField?: (field: FieldDef, context: AutoFormFieldContext) => React.ReactNode | undefined
    /** Entity-specific input beside the rows of a table part, such as a scheme that adds them. */
    renderPart?: (part: MetadataTablePart, context: AutoFormPartContext) => React.ReactNode
}

export interface AutoFormPartContext {
    rows: JsonObject[]
    /** Adds rows to the draft; absent when the part is read-only. */
    append?: (rows: JsonObject[]) => void
}

export interface AutoFormFieldContext {
    value: JsonValue | undefined
    values: Record<string, JsonValue | undefined>
    /** Decorate an editable field without replacing its picker and creation workflow. */
    renderDefault?: () => React.ReactNode
    onChange: (value: JsonValue) => void
    readOnly: boolean
}

/** System/auto-managed fields that should not appear in the form */
/** Tab value of the "Сведения" section when table parts are on tabs. */
/**
 * Requisites of a document with lines: one column, two or four by the form's
 * own width. Never three: an amount would part from its currency.
 */
const DENSE_FIELD_GRID = "grid grid-cols-1 gap-x-4 gap-y-3 [@container(min-width:28rem)_and_(max-width:51.99rem)]:grid-cols-2 [@container(min-width:52rem)]:grid-cols-4"
/** Takes the height left in the form's column, and no less than some five lines with the header and the totals. */
const FILL_COLUMN = "md:flex md:min-h-72 md:shrink-0 md:grow md:basis-0 md:flex-col"
const NO_FIELDS: readonly string[] = []
const DETAILS_TAB = "__details"
const DETAILS_TITLE = "Сведения"

const HIDDEN_FIELDS = new Set([
    "id", "version", "deletionMark", "attributes",
    "createdAt", "updatedAt", "createdBy", "updatedBy",
    "posted", "postedVersion",
])

function isFormToolbarAction(action: EntityActionDef): boolean {
    if (action.scope !== "item" || !action.ui?.formToolbar) return false
    return ["GET", "POST", "PUT", "PATCH", "DELETE"].includes(action.method.toUpperCase())
}

function isActionAllowedInState(action: EntityActionDef, status: JsonValue | undefined): boolean {
    if (!action.allowedStates?.length) return true
    return typeof status === "string" && action.allowedStates.includes(status)
}

function buildItemActionPath(basePath: string, id: string, action: EntityActionDef): string {
    const rel = action.path.startsWith("/") ? action.path : `/${action.path}`
    return `${basePath}${rel
        .replace(":id", encodeURIComponent(id))
        .replace("{id}", encodeURIComponent(id))}`
}

/**
 * Money typed in the document's currency (major units, "1 999,99") and sent
 * as minor units, exactly: more places than the currency has are refused,
 * not rounded, since the user typed them.
 */
function MajorMoneyInput({ id, value, currency, disabled, readOnly, autoFocus, onChange }: {
    id: string
    value: JsonValue | undefined
    currency: DocumentCurrency
    disabled: boolean
    readOnly: boolean
    autoFocus: boolean
    onChange: (minor: string) => void
}) {
    const [draft, setDraft] = useState<string | null>(null)
    const parse = (text: string): { minor: string } | { error: string } => {
        try {
            return { minor: majorToMinor(text.replace(/[\s\u00a0]/g, ""), currency.scale) }
        } catch (error) {
            return { error: error instanceof Error ? error.message : "Введите сумму" }
        }
    }
    const shown = draft ?? moneyText(value, currency.scale)
    const parsed = draft !== null && draft.trim() !== "" ? parse(draft) : null
    const error = parsed && "error" in parsed ? parsed.error : null
    return (
        <div className="grid gap-1">
            <div className="relative">
                <Input id={id} type="text" inputMode="decimal" autoComplete="off" value={shown} className="pr-12 text-right tabular-nums"
                    aria-invalid={!!error} disabled={disabled} readOnly={readOnly} autoFocus={autoFocus}
                    onChange={(event) => {
                        const text = event.target.value
                        setDraft(text)
                        if (!text.trim()) onChange("")
                        else {
                            const result = parse(text)
                            onChange("minor" in result ? result.minor : "")
                        }
                    }}
                    onBlur={() => { if (!error) setDraft(null) }} />
                <span className="pointer-events-none absolute right-2.5 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">{currency.code}</span>
            </div>
            {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
        </div>
    )
}

/** Where the parentId of a hierarchical catalog picks its parent. */
interface ParentPicker {
    endpoint: string
    /** Set when only a group may be a parent. */
    filter?: AdvancedFilterItem[]
    /** The stored record: neither it nor its descendants may be its parent. */
    exclude?: string
}

export function fieldToInput(
    field: FieldDef,
    value: JsonValue | undefined,
    onChange: (name: string, val: JsonValue) => void,
    disabled: boolean,
    readOnly: boolean,
    isFirstEditable = false,
    writeOnlyConfigured = false,
    currency: DocumentCurrency | null = null,
    placeholder?: string,
    parent?: ParentPicker,
    errorId?: string,
    /** Lets the picker create a record for this field; only a form that takes it back passes it. */
    onCreateReference?: (field: string, endpoint: string, name: string) => void,
    /** The owner whose records a reference to a subordinate catalog picks. */
    owner?: FieldOwner,
) {
    const v = value ?? ""
    const handleChange = (val: JsonValue) => onChange(field.name, val)
    const effectiveReadOnly = readOnly || !!field.readOnly

	if (field.writeOnly) {
		return (
			<Input
				id={field.name}
				type="password"
				value={typeof value === "string" ? value : ""}
				onChange={(event) => handleChange(event.target.value)}
				disabled={disabled}
				readOnly={effectiveReadOnly}
				autoComplete="new-password"
				placeholder={writeOnlyConfigured ? "Введите новый ключ для замены" : "Введите ключ"}
				autoFocus={isFirstEditable}
			/>
		)
	}

    switch (field.type) {
        case "boolean":
            return (
                <Switch
                    id={field.name}
                    checked={!!v}
                    onCheckedChange={handleChange}
                    disabled={disabled || effectiveReadOnly}
                />
            )
        case "date":
            // A calendar day: no time, and the same day in every time zone.
            return (
                <DatePicker
                    id={field.name}
                    value={typeof v === "string" ? parseWireDate(v) : undefined}
                    onChange={(date) => {
                        // The picker also reports a day left as it was on blur; that is no edit.
                        const day = date ? calendarDay(date) : null
                        if (day !== (v || null)) handleChange(day)
                    }}
                    disabled={disabled || effectiveReadOnly}
                />
            )
        case "datetime":
            return (
                <DateTimePicker
                    id={field.name}
                    value={typeof v === "string" ? parseWireDate(v) : undefined}
                    onChange={(date) => handleChange(date ? date.toISOString() : null)}
                    disabled={disabled || effectiveReadOnly}
                />
            )
        case "money":
            if (currency) {
                return <MajorMoneyInput key={currency.scale} id={field.name} value={value} currency={currency} disabled={disabled} readOnly={effectiveReadOnly}
                    autoFocus={isFirstEditable} onChange={handleChange} />
            }
            return (
                <div className="grid gap-1">
                    <Input id={field.name} type="text" inputMode="numeric" value={String(v)}
                        onChange={(e) => handleChange(e.target.value)}
                        aria-invalid={v !== "" && !minorUnitsSchema.safeParse(v).success}
                        disabled={disabled} readOnly={effectiveReadOnly} autoFocus={isFirstEditable} />
                    <p className="text-xs text-muted-foreground">В минимальных единицах валюты: например, 100 копеек = 1 рубль.</p>
                    {v !== "" && !minorUnitsSchema.safeParse(v).success && <p role="alert" className="text-xs text-destructive">Введите целое число минимальных единиц в допустимом диапазоне</p>}
                </div>
            )
        case "integer":
        case "number":
        case "decimal":
            return (
                <Input
                    id={field.name}
                    type="number"
                    value={String(v)}
                    onChange={(e) => {
                        const raw = e.target.value
                        // Preserve original type: if server sent a string (e.g. RawAmount),
                        // keep it as string to match Go DTO contract.
                        if (typeof value === "string") {
                            handleChange(raw === "" ? "0" : raw)
                        } else {
                            handleChange(raw === "" ? 0 : Number(raw))
                        }
                    }}
                    disabled={disabled}
                    readOnly={effectiveReadOnly}
                    step={field.type === "integer" ? 1 : "any"}
                    autoFocus={isFirstEditable}
                />
            )
        case "typed_ref":
            return <CompoundReferenceField id={field.name} value={typedRefValue(value)} allowedRefTypes={field.allowedRefTypes}
                disabled={disabled || effectiveReadOnly} onChange={ref => handleChange(ref ? { ...ref } : null)} />
        case "id": // a technical identifier has no object to pick
        case "reference": {
            const changeReference = (id: string) => handleChange(id === "" && !field.required ? null : id)
            if (field.referenceType === "user") {
                return (
                    <UserPicker
                        id={field.name}
                        value={typeof v === "string" ? v : ""}
                        onChange={changeReference}
                        disabled={disabled || effectiveReadOnly}
                    />
                )
            }
            if (field.referenceType === "parent" && parent) {
                return (
                    <ReferenceField
                        id={field.name}
                        value={typeof v === "string" ? v : ""}
                        onChange={changeReference}
                        apiEndpoint={parent.endpoint}
                        filter={parent.filter}
                        excludeSubtreeOf={parent.exclude}
                        placeholder={parent.filter ? "Выберите группу…" : "Выберите…"}
                        disabled={disabled}
                        readOnly={effectiveReadOnly}
                    />
                )
            }
            if (field.referenceType && field.referenceType !== "parent") {
                const endpoint = resolveRefEndpoint(field.referenceType)
                if (endpoint) {
                    return (
                        <ReferenceField
                            id={field.name}
                            value={typeof v === "string" ? v : ""}
                            onChange={changeReference}
                            apiEndpoint={endpoint}
                            filter={ownerFilter(owner)}
                            placeholder={ownerHint(owner) ?? "Выберите…"}
                            disabled={disabled || (!!ownerHint(owner) && !v)}
                            readOnly={effectiveReadOnly}
                            onCreate={onCreateReference && ((name) => onCreateReference(field.name, endpoint, name))}
                        />
                    )
                }
            }
            // Fallback: unresolvable ref or parent — show text input
            return (
                <Input
                    id={field.name}
                    type="text"
                    value={String(v)}
                    onChange={(e) => changeReference(e.target.value)}
                    disabled={disabled}
                    readOnly={effectiveReadOnly}
                    autoFocus={isFirstEditable}
                />
            )
        }
        default:
            if (field.widget === "color" && field.enumValues) {
                return (
                    <ColorPicker
                        id={field.name}
                        value={typeof v === "string" ? v : ""}
                        onChange={handleChange}
                        options={field.enumValues}
                        disabled={disabled}
                        readOnly={effectiveReadOnly}
                    />
                )
            }
            // Enum fields: render as dropdown when enumValues are available
            if (field.enumValues && field.enumValues.length > 0) {
                return (
                    <Select
                        value={v ? String(v) : undefined}
                        onValueChange={handleChange}
                        disabled={disabled || effectiveReadOnly}
                    >
                        <SelectTrigger id={field.name}>
                            <SelectValue placeholder="Выберите…" />
                        </SelectTrigger>
                        <SelectContent>
                            {field.enumValues.map((ev) => (
                                <SelectItem key={ev.value} value={ev.value}>
                                    {ev.label}
                                </SelectItem>
                            ))}
                        </SelectContent>
                    </Select>
                )
            }
            return (
                <Input
                    id={field.name}
                    type={isSymbolField(field.name) ? "password" : "text"}
                    autoComplete={isSymbolField(field.name) ? "off" : undefined}
                    value={String(v)}
                    onChange={(e) => handleChange(e.target.value)}
                    onKeyDown={isSymbolField(field.name) ? (e) => {
                        if (disabled || effectiveReadOnly) return
                        if (e.key === "Enter") { e.preventDefault(); return }
                        const input = e.currentTarget
                        const key = scannerKey(e.nativeEvent, true)
                        if (key?.length === 1 && key !== e.key) {
                            e.preventDefault()
                            handleChange(input.value.slice(0, input.selectionStart ?? input.value.length) + key +
                                input.value.slice(input.selectionEnd ?? input.value.length))
                        }
                    } : undefined}
                    disabled={disabled}
                    readOnly={effectiveReadOnly}
                    autoFocus={isFirstEditable}
                    placeholder={placeholder}
                    aria-invalid={!!errorId}
                    aria-describedby={errorId}
                />
            )
    }
}

function allowsDocumentCreation(capabilities: DocumentCapabilities | undefined, copying: boolean): boolean {
    return hasDocumentCapability(capabilities, "create") && (!copying || hasDocumentCapability(capabilities, "copy"))
}

export default function AutoForm(props: AutoFormProps) {
    const pathname = usePathname()
    const search = useSearchParams()
    const tabId = tabIdForLocation(pathname, search)
    return <AutoFormContent key={tabId === pathname ? undefined : tabId} {...props} tabId={tabId} />
}

function AutoFormContent({ entityName, id, entityType, routePrefix, appendContent, initialValues: providedValues, hiddenFields = NO_FIELDS, readOnly = false, renderField, renderPart, renderDocumentActions, renderDraftActions, tabId }: AutoFormProps & { tabId: string }) {
    // A background refresh of the source must never reset a draft in use.
    const [initialValues] = useState(providedValues)
    const router = useRouter()
    const pathname = usePathname()
    const searchParams = useSearchParams()
    const options = useOptionAccess()
    const metadataRevision = useFieldMetadataRevision()
    const permissions = usePermissions()
    const copyFromId = searchParams?.get("copyFrom")
    const ownerFromURL = tabId !== pathname ? searchParams.get("ownerId") : null
    // A document filled from another one (ввод на основании): the source's key and id.
    const basisType = searchParams?.get("basisType")
    const basisId = searchParams?.get("basisId")
    const hasBasis = !!basisType && !!basisId
    const basisChoice = basisChoiceQuery(searchParams)
    const { closeOne, closeAndShowInList, closeAndReturn } = useCloseTab()
    const isNew = !id || id === "new"
    // This record is created for a reference field of another form, open in its tab.
    const referenceToken = useTabStateStore((store) => store.get(tabId, REFERENCE_TOKEN))
        ?? (isNew && tabId !== pathname ? searchParams.get(REFERENCE_REQUEST_PARAM) : null)
    const openTabs = useTabsStore((store) => store.tabs)
    const askedBy = findReferenceRequest(referenceToken)?.tabId
    const returnsRecord = !!askedBy && openTabs.some((tab) => tab.id === askedBy)
    const [askedName] = useState(() => isNew ? findReferenceRequest(referenceToken)?.request.name ?? "" : "")
    const isDocument = entityType === "document"
    const hasCachedMeta = useHasTabCache(tabStateKeys["autoFormMeta"])
    // A cached draft counts only once a read filled it: a tab left while the
    // first read was in flight keeps an empty draft that must be read again.
    const [hasCachedFormData] = useState(() => useTabStateStore.getState().get(tabId, AUTO_FORM_STATE_KEY)?.serverSnapshot != null)
    const hasCachedContent = hasCachedMeta && ((isNew && !copyFromId && !hasBasis && !ownerFromURL && !askedName) || hasCachedFormData)
    const [cachedMeta, setMeta] = useTabState(tabStateKeys["autoFormMeta"], null)
    const metaRef = useRef<EntityMetadata | null>(null)
    if (cachedMeta) {
        metaRef.current = cachedMeta
    }
    const meta = cachedMeta ?? metaRef.current
    const supportsCreate = !isDocument || allowsDocumentCreation(meta?.capabilities, !!copyFromId)
    const restoreDraft = !isNew || supportsCreate
    const { state: formState, edit: editDraft, startRead, finishRead, startSave, finishSave, current: currentDraft } = useAutoFormDraft(tabId, restoreDraft)
    const formData = formState.draft
    // The document's currency: its money reads and is typed in major units.
    const { currency, field: currencyField, loading: currencyLoading, retry: retryCurrency } = useDocumentCurrency(meta?.fields, formData)
    const generation = getSessionGeneration()
    const [confirmReload, setConfirmReload] = useState(false)
    const [loading, setLoading] = useState(!hasCachedContent)
    const [refreshing, setRefreshing] = useState(false)
    // The first POST can outlive this instance when the user switches tabs.
    const creating = useTabState(tabStateKeys.creatingDocument, false)
    const localSaving = useState(false)
    const [saving, setSaving] = isDocument && isNew ? creating : localSaving
    const [error, setError] = useState<string | null>(null)
    const getLabel = useMetadataStore((s) => s.getLabel)

    const basePath = entityType === "catalog" ? `/catalog/${routePrefix}` : `/document/${routePrefix}`
    const listPath = buildEntityUrlByRoute(routePrefix, entityType)
    const hierarchy = meta?.hierarchy
    const parentPicker = React.useMemo<ParentPicker | undefined>(() => hierarchy
        ? { endpoint: basePath, filter: hierarchy.folderParentOnly ? FOLDERS_ONLY : undefined, exclude: !isNew && id ? id : undefined }
        : undefined, [hierarchy, basePath, isNew, id])

    const closeCurrentTabOrGoToList = useCallback((savedId: string) => {
        closeAndShowInList(tabId, listPath, savedId)
    }, [closeAndShowInList, listPath, tabId])

    // Load metadata + entity data
    useEffect(() => {
        let cancelled = false
        const existingRead = !isNew && id ? startRead() : null
        async function load() {
            if (hasCachedContent) {
                setLoading(false)
                setRefreshing(true)
            } else {
                setRefreshing(false)
                setLoading(true)
            }
            setError(null)
            try {
                const metaData = await api.meta.getEntity(entityName)
                if (cancelled) return
                setMeta(metaData)

                if (isNew && isDocument && !allowsDocumentCreation(metaData.capabilities, !!copyFromId)) return

                // A new record starts with the defaults of the fields its create
                // request accepts; a copy keeps its source's values, empty ones too.
                const accepted = formRequestFieldNames("POST", basePath)
                // Lines are priced in the base currency until another is chosen, and
                // their columns say so: a required currency starts with it. Payments
                // have no lines; their currency is that of the cash desk or account.
                const pricedIn = isNew && isDocument && !copyFromId && metaData.tableParts?.some((part) => part.columns.some(editableMoney))
                    ? documentCurrencyField(metaData.fields) : undefined
                const fillCurrency = async (data: JsonObject): Promise<JsonObject> => {
                    if (!pricedIn?.required || data[pricedIn.name] || !isWritableField(pricedIn, accepted)) return data
                    const base = await loadBaseCurrency()
                    return base ? { ...data, [pricedIn.name]: base } : data
                }
                const fillDefaults = (data: JsonObject) => {
                    const fields = metaData.fields.filter((field) => field.calc || isWritableField(field, accepted))
                    const dated = isDocument ? withDocumentDate(data, fields) : data
                    return copyFromId ? dated : withFieldDefaults(dated, fields)
                }

                if (existingRead && id) {
                    const entity = await apiFetch<JsonObject>(`${basePath}/${id}`)
                    if (cancelled) return
                    finishRead(parseEntityValues(metaData, entity), existingRead)
                } else if (isNew && (copyFromId || (basisType && basisId)) && !hasCachedFormData) {
                    const ticket = startRead()
                    // A copy reads the source; a document on a basis asks the
                    // server for the draft it fills from the source.
                    const sourceEntity = basisType && basisId
                        ? await apiFetch<JsonObject>(`${basePath}/based-on/${encodeURIComponent(basisType)}/${encodeURIComponent(basisId)}${basisChoice}`)
                        : await apiFetch<JsonObject>(`${basePath}/${copyFromId}`)
                    if (cancelled) return
                    const parsed = parseEntityValues(metaData, sourceEntity)
                    const copiedData: JsonObject = { ...parsed }
                    delete copiedData.id
                    delete copiedData.version
                    delete copiedData.deletionMark
                    delete copiedData.createdAt
                    delete copiedData.updatedAt
                    delete copiedData.createdBy
                    delete copiedData.updatedBy
                    delete copiedData.code
                    delete copiedData.number
                    if (!hasBasis) {
                        delete copiedData.basis
                        delete copiedData.basisDisplay
                    }
                    if ("posted" in copiedData) {
                        copiedData.posted = false
                    }
                    // A copy is a new document of today, not one more of its
                    // source's date, which may be in a month already closed.
                    // Set here, as the form may not show the date at all.
                    if (isDocument && copyFromId && copiedData.date) copiedData.date = new Date().toISOString()
                    // A draft leaves the references it does not fill as the
                    // nil ID: they are empty, not a missing element.
                    for (const field of metaData.fields) {
                        if (field.type === "reference" && copiedData[field.name] === NIL_ID) delete copiedData[field.name]
                    }
                    const own = copyFromId ? withoutSourceValues(copiedData, metaData) : copiedData
                    const filled = await fillCurrency(fillDefaults(own))
                    if (cancelled) return
                    finishRead(filled, ticket, true)
                } else if (isNew && !hasCachedFormData) {
                    const ticket = startRead()
                    const seed: JsonObject = {}
                    if (initialValues) {
                        for (const field of metaData.fields) {
                            if (!field.calc && !metaData.disabledFields?.includes(field.name) && isWritableField(field, accepted) && Object.hasOwn(initialValues, field.name)) {
                                seed[field.name] = initialValues[field.name]
                            }
                        }
                    }
                    const initial = await fillCurrency(fillDefaults({
                        ...seed,
                        ...(metaData.owner && ownerFromURL ? { ownerId: ownerFromURL } : {}),
                        ...(askedName && metaData.fields.some((field) => field.name === "name" && field.type === "string" && isWritableField(field, accepted)) ? { name: askedName } : {}),
                    }))
                    if (cancelled) return
                    if (Object.keys(initial).length > 0) finishRead(initial, ticket)
                }
            } catch (err) {
                if (!cancelled) {
                    setError(err instanceof Error ? err.message : "Failed to load")
                }
            } finally {
                if (!cancelled) {
                    setLoading(false)
                    setRefreshing(false)
                }
            }
        }
        load()
        return () => { cancelled = true }
    }, [entityName, metadataRevision, id, isNew, isDocument, copyFromId, ownerFromURL, askedName, basisType, basisId, hasBasis, basisChoice, basePath, hasCachedContent, hasCachedFormData, initialValues, setMeta, startRead, finishRead])

    // Update tab title when entity data loads (e.g. "CP-001 (Крипто-платежи)")
    // entityName may be PascalCase (from registry) or snake_case (from metadata key) —
    // resolve via byName first, then byKey, then fall back to meta.presentation.
    const getEntityByName = useMetadataStore((s) => s.getEntityByName)
    const entityMeta = getEntityByName(entityName) ?? useMetadataStore.getState().byKey[entityName]
    const entityLabel = entityMeta?.presentation?.singular
        ?? meta?.presentation?.singular
        ?? getLabel(entityName, "singular")
    const displayNumber = (typeof formData.number === "string" && formData.number) || (typeof formData.name === "string" ? formData.name : undefined)
    const tabTitle = useTabTitle(displayNumber, entityLabel, isNew ? newRecordMark(entityMeta?.presentation?.new ?? meta?.presentation?.new, !!copyFromId) : undefined, tabId)

    const documentCapabilities = isDocument ? meta?.capabilities : undefined
    const hasDocCapability = useCallback(
        (key: keyof DocumentCapabilities) => hasDocumentCapability(documentCapabilities, key),
        [documentCapabilities],
    )
    const postPermission = entityPostPermission(entityMeta)
    const unpostPermission = entityActionPermission(entityMeta, "unpost")
    const deletePermission = entityActionPermission(entityMeta, "delete")
    const updatePermission = entityUpdatePermission(entityMeta)
    const supportsPost = !readOnly && isDocument && !isNew && hasDocCapability("post") && allowed(postPermission, permissions.has)
    const supportsUnpost = !readOnly && isDocument && !isNew && hasDocCapability("unpost") && allowed(unpostPermission, permissions.has)
    const supportsSetDeletionMark = !readOnly && isDocument && !isNew && hasDocCapability("setDeletionMark") && allowed(deletePermission, permissions.has)
    const canPost = supportsPost
    // A new document is posted by the request that creates it. Without the
    // right to post the form only saves it.
    const canPostNew = !readOnly && isDocument && isNew && supportsCreate && hasDocCapability("post")
        && !!postPermission && permissions.has(postPermission)
        && !!formRequestFieldNames("POST", basePath)?.has("postImmediately")
    const canUnpost = supportsUnpost
    const canRepost = isDocument && !isNew && hasDocCapability("repost") && allowed(postPermission, permissions.has)
    const canSetDeletionMark = supportsSetDeletionMark
    const canShowMovements = isDocument && !isNew && hasDocCapability("movements")
    const canShowRelatedDocuments = isDocument && !isNew && hasDocCapability("relatedDocuments")
    // Print forms are opt-in: an absent flag must not render a menu that 404s.
    const canPrint = isDocument && !isNew && !!id && hasDocCapability("printForms")
    const supportsExistingSave = (!isDocument && allowed(updatePermission, permissions.has))
        || (isDocument && hasDocCapability("update") && allowed(updatePermission, permissions.has) && (!formData.posted || canRepost))
    const supportsSaveCurrent = isNew ? supportsCreate : supportsExistingSave
    const formReadOnly = readOnly || !supportsSaveCurrent

    // Table-part line fields come from the form's own request contract: create
    // for a new document, update (repost takes the same request) otherwise.
    const formRoute = isNew ? basePath : `${basePath}/${id}`
    const tablePartFields = React.useMemo(() => formRequestParts(isNew ? "POST" : "PUT", formRoute), [isNew, formRoute])
    // Fields the form's own request does not accept are shown read-only, placed by
    // lib/form-layout, instead of as inputs whose values would be dropped.
    const formRequestFields = React.useMemo(() => formRequestFieldNames(isNew ? "POST" : "PUT", formRoute), [isNew, formRoute])
    // A catalog's blank name shows under the field as soon as the user leaves it.
    const nameRules: FieldRule<JsonObject>[] = !isDocument && !formReadOnly && meta?.fields.some((field) =>
        field.name === "name" && field.required && !hiddenFields.includes(field.name) && isWritableField(field, formRequestFields))
        ? [{ field: "name", validate: (draft) => typeof draft.name === "string" && draft.name.trim() ? null : "Укажите наименование" }]
        : []
    const { fieldErrors, handleBlur, validateAll, clearAllErrors } = useFormValidation({ rules: nameRules })
    const [activePart, setActivePart] = useState<string | undefined>(undefined)
    const [partError, setPartError] = useState<string | null>(null)
    // The lines have the form to themselves: the requisites and the comment are put away until asked for.
    const [linesExpanded, storeLinesExpanded] = useTabState(tabStateKeys.linesExpanded, false)
    const [contentRef, rememberLayout] = useCoverMotion<HTMLDivElement>(linesExpanded)
    const setLinesExpanded = useCallback((expanded: boolean) => {
        rememberLayout()
        storeLinesExpanded(expanded)
    }, [rememberLayout, storeLinesExpanded])
    // The table part cell a failed save takes the user to.
    const [lineFocus, setLineFocus] = useState<{ part: string; line: number; column: string; seq: number } | null>(null)

    const [previousScale, setPreviousScale] = useTabState(pendingMoneyScale, null)
    const scale = currency?.scale
    const headerMoney = React.useMemo(() => meta?.fields.filter(field =>
        editableMoney(field) && (!formRequestFields || formRequestFields.has(field.name))) ?? [], [meta, formRequestFields])
    const hiddenColumns = React.useMemo(() => Object.fromEntries((meta?.tableParts ?? []).map(part => [part.name,
        new Set([...HIDDEN_FIELDS, ...hiddenFields.filter(name => name.startsWith(part.name + ".")).map(name => name.slice(part.name.length + 1))])])), [meta, hiddenFields])
    const lineMoney = React.useMemo(() => (meta?.tableParts ?? []).map(part => ({
        part, columns: part.columns.filter(col => editableMoney(col) && isEditableColumn(col, tablePartFields[part.name] ?? null, formReadOnly)),
        rows: z.array(jsonObjectSchema).parse(formData[part.name] ?? []),
    })), [meta, formData, formReadOnly, tablePartFields])
    const needsScale = currencyField && (headerMoney.length > 0 || lineMoney.some(({ columns }) => columns.length > 0))
    const awaitingScale = !!needsScale && scale === undefined
    const hasMoney = (row: JsonObject, fields: MetadataField[]) =>
        fields.some(field => row[field.name] != null && row[field.name] !== "")
    const hasAmounts = !!needsScale && (hasMoney(formData, headerMoney)
        || lineMoney.some(({ rows, columns }) => columns.length > 0 && rows.some(row => hasMoney(row, columns))))
    const currencyLocked = saving || (awaitingScale && hasAmounts && previousScale === null)
    // A payment is in the currency of its cash desk or bank account, and the
    // server accepts no other: choosing the account chooses the currency.
    const [accountCurrency, setAccountCurrency] = useState<string | null>(null)
    const followAccountCurrency = useCallback(async (name: string, value: JsonValue) => {
        if (!isDocument || !currencyField?.required || typeof value !== "string" || !value) return
        if (meta?.tableParts?.some((part) => part.columns.some(editableMoney))) return
        const field = meta?.fields.find((item) => item.name === name)
        if (field?.type !== "reference" || !field.required || !field.referenceType || field.name === currencyField.name) return
        const endpoint = resolveRefEndpoint(field.referenceType)
        if (!endpoint) return
        try {
            const account = await apiFetch<JsonObject>(`${endpoint}/${value}`)
            if (!isCurrentSession(generation) || currentDraft().draft[name] !== value) return
            if (typeof account.currencyId === "string" && account.currencyId) setAccountCurrency(account.currencyId)
        } catch {
            // The currency stays for the user to choose.
        }
    }, [isDocument, currencyField, meta, generation, currentDraft])
    const handleFieldChange = useCallback((name: string, value: JsonValue) => {
        if (name === currencyField?.name && formData[name] !== value) {
            if (currencyLocked) return
            // A second selection changes the target only. The draft still uses the original unit.
            setPreviousScale(hasAmounts ? previousScale ?? scale ?? null : null)
        }
        const next = editDraft(name, value)
        void followAccountCurrency(name, value)
        const fields = meta?.fields ?? []
        // What was chosen among the records of another owner goes with it.
        if ((formData[name] ?? null) !== value) {
            for (const [owned, empty] of Object.entries(withoutOwned(name, fields, meta?.tableParts ?? [], next.draft))) editDraft(owned, empty)
        }
        // Calculated header fields follow their inputs as the user types; the
        // server computes the stored value on save.
        if (!hasFormulas(fields)) return
        const computed = applyFormulas(next.draft, fields)
        for (const field of fields) {
            if (field.calc && computed[field.name] !== next.draft[field.name]) editDraft(field.name, computed[field.name])
        }
    }, [editDraft, meta, currencyField, formData, currencyLocked, hasAmounts, previousScale, scale, setPreviousScale, followAccountCurrency])

    // «Создать» in a picker of this form, and the record coming back to its field.
    const createReference = useCallback((target: ReferenceTarget, endpoint: string, name: string) => {
        const columns = target.part ? meta?.tableParts?.find((part) => part.name === target.part?.name)?.columns : meta?.fields
        const field = columns?.find((item) => item.name === target.field)
        const { draft } = currentDraft()
        const rows = target.part ? draft[target.part.name] : undefined
        const line = field && columns && ownedByLine(field, columns) && Array.isArray(rows)
            ? (rows as JsonObject[]).find((row, index) => rowKey(row, index) === target.part?.line) : undefined
        const ownerId = field && (line ? fieldOwner(field, columns ?? [], line) : fieldOwner(field, meta?.fields ?? [], draft))?.id
        const url = requestReference(tabId, { target, endpoint, name, ...(ownerId ? { ownerId } : {}) })
        if (url) router.push(url)
    }, [tabId, router, meta, currentDraft])
    const references = useTabStateStore((store) => store.get(tabId, REFERENCE_REQUESTS))
    const [createdToken, created] = Object.entries(references ?? {}).find(([, request]) => request.created) ?? []
    useEffect(() => {
        if (!createdToken || !created?.created || loading || saving || !meta) return
        const { target, endpoint, created: record } = created
        if (target.part && !formReadOnly) {
            // The table part takes it itself; it is mounted only on its own tab.
            setActivePart(target.part.name)
            return
        }
        if (target.field === currencyField?.name && currencyLocked) return
        if (!takeReference(tabId, createdToken) || formReadOnly) return
        rememberReference(endpoint, record)
        setLinesExpanded(false)
        handleFieldChange(target.field, record.id)
        requestAnimationFrame(() => document.getElementById(target.field)?.focus())
    }, [createdToken, created, loading, saving, meta, formReadOnly, currencyField, currencyLocked, tabId, handleFieldChange, setLinesExpanded])
    const takeCreated = useCallback((token: string) => {
        const request = takeReference(tabId, token)
        if (request?.created) rememberReference(request.endpoint, request.created)
        return !!request
    }, [tabId])

    useEffect(() => {
        if (accountCurrency === null || currencyLocked || !currencyField) return
        setAccountCurrency(null)
        if (formData[currencyField.name] !== accountCurrency) handleFieldChange(currencyField.name, accountCurrency)
    }, [accountCurrency, currencyLocked, currencyField, formData, handleFieldChange])

    useLayoutEffect(() => {
        if (previousScale === null) return
        // receiveRead shares the snapshot with the draft only when it replaces it.
        // Equal minor units after a user edit can still mean different amounts.
        if (formData === formState.serverSnapshot) {
            setPreviousScale(null)
            return
        }
        if (scale === undefined || !meta) return
        setPreviousScale(null)
        if (formReadOnly || scale === previousScale) return
        const update = (row: JsonObject, fields: MetadataField[]) => {
            const changes: JsonObject = {}
            for (const { name } of fields) {
                if (row[name] == null || row[name] === "") continue
                const next = rescaleMoney(row[name], previousScale, scale)
                if (next !== row[name]) changes[name] = next
            }
            return changes
        }
        for (const [name, value] of Object.entries(update(formData, headerMoney))) handleFieldChange(name, value)
        for (const { part, columns, rows } of lineMoney) {
            let changed = false
            const next = rows.map(row => {
                const changes = update(row, columns)
                if (!Object.keys(changes).length) return row
                changed = true
                return { ...row, ...changes }
            })
            if (changed) handleFieldChange(part.name, next)
        }
    }, [previousScale, scale, setPreviousScale, meta, formState.serverSnapshot, formReadOnly, formData, headerMoney, lineMoney, handleFieldChange])

    const moneyError = currency && currencyField ? `Введите сумму в ${currency.code}` : null
    const invalidHeader = headerMoney.filter(field => formData[field.name] === "").map(field => field.name)
    const invalidLine = React.useMemo(() => {
        for (const { part, columns, rows } of lineMoney) {
            if (!columns.length) continue
            for (const [index, row] of rows.entries()) {
                const col = columns.find(field => row[field.name] === "")
                if (col) return { part, index, col }
            }
        }
    }, [lineMoney])
    const currencyError = awaitingScale && !currencyLoading ? "Не удалось загрузить точность валюты" : null
    const moneyBlocked = currencyError ?? (awaitingScale || previousScale !== null
        ? "Дождитесь загрузки валюты"
        : invalidHeader.length || invalidLine ? moneyError : null)

    // Background refresh observes the server without replacing a dirty draft.
    const refetchDoc = useCallback(async (discard = false) => {
        if (!id || isNew || !meta) return
        if (!discard && isCurrentSession(generation)) invalidateListPage(listPath)
        const ticket = startRead()
        setRefreshing(true)
        try {
            const entity = await apiFetch<Record<string, JsonValue>>(`${basePath}/${id}`)
            finishRead(parseEntityValues(meta, entity), ticket, discard)
            if (discard) clearAllErrors()
            setError(null)
        } catch (err) {
            if (!isCurrentSession(generation)) return
            setError("Не удалось обновить карточку")
            throw err
        } finally { if (isCurrentSession(generation)) setRefreshing(false) }
    }, [id, isNew, basePath, listPath, startRead, finishRead, generation, meta, clearAllErrors])

    const requestReload = () => {
        if (currentDraft().dirty) setConfirmReload(true)
        else void refetchDoc(true).catch(() => undefined)
    }

    // Someone else saved the record first: the warning over the form tells it and
    // offers to refresh. A form without edits simply takes the new data.
    const reportFailure = useCallback(async (err: ApiError, fallback: string) => {
        if (err.parsedBody?.code === "CONCURRENT_MODIFICATION") {
            const { baseVersion: shown, conflict: told } = currentDraft()
            await refetchDoc().catch(() => undefined)
            if (!isCurrentSession(generation)) return
            if (currentDraft().conflict) {
                if (told) toast.error("Сначала обновите карточку: её данные на сервере уже другие.")
                return
            }
            if (currentDraft().baseVersion !== shown) {
                toast.error("Эти данные успел записать кто-то ещё. Показаны новые, повторите действие.")
                return
            }
        }
        showApiError(err, fallback)
    }, [currentDraft, refetchDoc, generation])

    const decision = useReasonedDecision(refetchDoc)
    const actionAvailabilityResult = z.record(z.string(), z.object({
        allowed: z.boolean(), reasonCode: z.string().optional(), decisionMode: z.enum(["independent", "admin_self"]).optional(),
    })).safeParse(formData.actionAvailability)
    const actionAvailability = actionAvailabilityResult.success ? actionAvailabilityResult.data : undefined

    const handleSave = async (andClose: boolean = false, andPost: boolean = false) => {
        if (formReadOnly || !meta || saving) return
        if (!validateAll(currentDraft().draft)) return
        if (moneyBlocked) {
            // What to correct is among the requisites.
            if (currencyError || invalidHeader.length) setLinesExpanded(false)
            toast.error(moneyBlocked)
            return
        }
        const ticket = startSave()
        const snapshot = currentDraft()
        setSaving(true)
        try {
            const data = !isNew && snapshot.baseVersion !== null ? { ...ticket.draft, version: snapshot.baseVersion } : ticket.draft
            for (const field of meta.fields) {
                if (field.type === "money" && !field.readOnly && data[field.name] !== undefined) {
                    if (!minorUnitsSchema.safeParse(data[field.name]).success) throw new Error(`${field.label ?? field.name}: введите целое число минимальных единиц в допустимом диапазоне`)
                }
            }
            checkRequiredCells(meta.tableParts ?? [], data, tablePartFields)
            setPartError(null)
            const requisites = entityType === "catalog" ? buildCatalogFormPayload(meta.fields, data, isNew, hiddenFields)
                : andPost ? { ...data, postImmediately: true } : data
            const repost = !isNew && isDocument && ticket.draft.posted
            const target = isNew ? basePath : `${basePath}/${id}${repost ? "/repost" : ""}`
            const payload = projectFormRequest(isNew ? "POST" : "PUT", target, requisites, meta.disabledFields)
            parseEntityValues(meta, payload, "request")
            const response = await apiFetch<Record<string, JsonValue>>(target, { method: isNew ? "POST" : "PUT", body: JSON.stringify(payload) })
            const next = finishSave(parseEntityValues(meta, response), ticket)
            invalidateListPage(listPath)
            toast.success(repost ? "Записано и перепроведено" : andPost ? "Проведено" : "Записано")
            const savedId = typeof response.id === "string" ? response.id : id
            if (andClose && !next.dirty && savedId) {
                const returnTo = deliverReference(referenceToken, { id: savedId, name: String(response.name ?? response.code ?? savedId) })
                if (returnTo) closeAndReturn(tabId, returnTo)
                else closeCurrentTabOrGoToList(savedId)
            } else if (isNew && typeof response.id === "string") {
                const editPath = buildEntityUrlByRoute(routePrefix, entityType, response.id)
                const tabs = useTabStateStore.getState()
                tabs.set(editPath, AUTO_FORM_STATE_KEY, next)
                tabs.set(editPath, tabStateKeys["autoFormMeta"], meta)
                moveReferenceState(tabId, editPath, referenceToken)
                tabs.set(editPath, tabStateKeys.linesExpanded, tabs.get(tabId, tabStateKeys.linesExpanded) ?? false)
                if (isDocument) tabs.set(editPath, pendingMoneyScale, tabs.get(tabId, pendingMoneyScale) ?? null)
                useTabsStore.getState().openTab({ id: editPath, url: editPath, title: String(response.name ?? response.number ?? entityLabel), isDirty: next.dirty })
                useTabsStore.getState().setTabDirty(tabId, false)
                closeOne(tabId)
                router.push(editPath)
            }
        } catch (err) {
            if (!isCurrentSession(generation)) return
            if (err instanceof ApiError) {
                await reportFailure(err, `${andPost ? "Не удалось провести документ" : "Не удалось сохранить данные"} (код ${err.status})`)
            } else if (err instanceof LineInputError) {
                setPartError(err.part)
                setActivePart(err.part)
                setLineFocus({ part: err.part, line: err.line, column: err.column, seq: Date.now() })
                toast.error(err.message)
            } else {
                // A requisite is missing or wrong: the form shows it.
                if (err instanceof z.ZodError && !meta.tableParts?.some((part) => part.name === err.issues[0]?.path[0])) setLinesExpanded(false)
                toast.error((err instanceof Error ? formRequestErrorMessage(meta, ticket.draft, err) : null) ?? "Не удалось сохранить данные")
            }
        } finally {
            if (isCurrentSession(generation)) setSaving(false)
        }
    }

    // ── Document-mode: write current form state + post ───────────────────
    const postCurrentDocument = async (closeAfter: boolean, changes?: JsonObject) => {
        if (!isDocument || isNew || !meta) return
        if (moneyBlocked) {
            // What to correct is among the requisites.
            if (currencyError || invalidHeader.length) setLinesExpanded(false)
            toast.error(moneyBlocked)
            return
        }
        if (!canPost) {
            toast.error("Проведение этого документа недоступно")
            return
        }
        if (saving) return
        const ticket = startSave()
        setSaving(true)
        try {
            // The form's body goes out only when the form itself may be written;
            // a read-only draft is posted as stored.
            if (canRepost && !formReadOnly) {
                const target = `${basePath}/${id}/repost`
                const values = changes ? { ...ticket.draft, ...changes } : ticket.draft
                checkRequiredCells(meta.tableParts ?? [], values, tablePartFields)
                const payload = projectFormRequest("PUT", target, values, meta.disabledFields)
                parseEntityValues(meta, payload, "request")
                const updated = await apiFetch<Record<string, JsonValue>>(target, { method: "PUT", body: JSON.stringify(payload) })
                finishSave(parseEntityValues(meta, updated), ticket)
                invalidateListPage(listPath)
            } else {
                // Without the repost right a writable draft is saved first:
                // posting takes the stored document, and the edits would be
                // left behind in a form that can no longer write them.
                const snapshot = currentDraft()
                if (!formReadOnly && snapshot.dirty) {
                    const target = `${basePath}/${id}`
                    const data = snapshot.baseVersion !== null ? { ...ticket.draft, version: snapshot.baseVersion } : ticket.draft
                    checkRequiredCells(meta.tableParts ?? [], data, tablePartFields)
                    const payload = projectFormRequest("PUT", target, data, meta.disabledFields)
                    parseEntityValues(meta, payload, "request")
                    const updated = await apiFetch<Record<string, JsonValue>>(target, { method: "PUT", body: JSON.stringify(payload) })
                    finishSave(parseEntityValues(meta, updated), ticket)
                    invalidateListPage(listPath)
                }
                await apiFetch<void>(`${basePath}/${id}/post`, { method: "POST" })
                await refetchDoc()
            }
            if (closeAfter && !currentDraft().dirty) {
                closeCurrentTabOrGoToList(id)
                return
            }
            toast.success("Проведено")
        } catch (err) {
            if (!isCurrentSession(generation)) return
            if (err instanceof ApiError) {
                await reportFailure(err, "Не удалось провести документ")
            } else if (err instanceof LineInputError) {
                setPartError(err.part)
                setActivePart(err.part)
                setLineFocus({ part: err.part, line: err.line, column: err.column, seq: Date.now() })
                toast.error(err.message)
            } else {
                toast.error("Не удалось провести документ")
            }
        } finally {
            if (isCurrentSession(generation)) setSaving(false)
        }
    }

    // ── Document-mode: Unpost ────────────────────────────────────────────
    const handleUnpost = async () => {
        if (!isDocument || isNew) return
        if (!canUnpost) {
            toast.error("Отмена проведения этого документа недоступна")
            return
        }
        setSaving(true)
        try {
            await apiFetch(`${basePath}/${id}/unpost`, { method: "POST" })
            await refetchDoc()
            toast.success("Проведение отменено")
        } catch (err) {
            if (!isCurrentSession(generation)) return
            if (err instanceof ApiError) {
                await reportFailure(err, "Не удалось отменить проведение")
            } else {
                toast.error("Не удалось отменить проведение")
            }
        } finally {
            if (isCurrentSession(generation)) setSaving(false)
        }
    }

    // ── Document-mode: Toggle Deletion Mark ──────────────────────────────
    const handleToggleDeletionMark = async () => {
        if (!isDocument || isNew) return
        if (!canSetDeletionMark) {
            toast.error("Пометка удаления для этого документа недоступна")
            return
        }
        setSaving(true)
        try {
            const marked = !formData.deletionMark
            await apiFetch(`${basePath}/${id}/deletion-mark`, {
                method: "POST",
                body: JSON.stringify({ marked }),
            })
            await refetchDoc()
            toast.success(marked ? "Помечен на удаление" : "Пометка снята")
        } catch (err) {
            if (!isCurrentSession(generation)) return
            if (err instanceof ApiError) {
                await reportFailure(err, "Не удалось изменить пометку")
            } else {
                toast.error("Не удалось изменить пометку")
            }
        } finally {
            if (isCurrentSession(generation)) setSaving(false)
        }
    }

    const handleCustomAction = useCallback(async (action: EntityActionDef) => {
        if (!id || isNew) return
        setSaving(true)
        try {
            await apiFetch<void>(buildItemActionPath(basePath, id, action), {
                method: action.method.toUpperCase(),
                headers: action.idempotent ? idempotencyHeaders() : undefined,
            })
            await refetchDoc()
            toast.success(action.label)
        } catch (err) {
            if (!isCurrentSession(generation)) return
            if (err instanceof ApiError) {
                await reportFailure(err, `Не удалось выполнить действие "${action.label}"`)
            } else {
                toast.error(`Не удалось выполнить действие "${action.label}"`)
            }
        } finally {
            if (isCurrentSession(generation)) setSaving(false)
        }
    }, [basePath, id, isNew, refetchDoc, reportFailure, generation, setSaving])

    const requestCustomAction = useCallback((action: EntityActionDef) => {
        if (decision.pending || decision.busy || saving) return
        if (action.input?.kind === "reasonedDecision") {
            const availability = actionAvailability?.[action.key]
            if (!id || !availability?.allowed || loading || refreshing || error || !Number.isInteger(formData.version)) return
            decision.open({ action, path: buildItemActionPath(basePath, id, action), version: formData.version as number, availability,
                summary: (action.input.summaryFields ?? []).map((field) => ({ label: meta?.fields.find((item) => item.name === field)?.label ?? field, value: String(formData[field] ?? "—") })) })
            return
        }
        void handleCustomAction(action)
    }, [handleCustomAction, decision, saving, actionAvailability, id, loading, refreshing, error, formData, meta, basePath])

    const hasFormContent = !!meta && (isNew || Object.keys(formData).length > 0 || hasCachedContent)

    // During tab navigation/close, Next.js updates pathname context before unmounting
    // this component. Check if this form is still on its expected route.
    const expectedPath = buildEntityUrlByRoute(routePrefix, entityType, isNew ? undefined : id, isNew ? "new" : undefined)
    const isStaleRender = pathname !== expectedPath

    // If navigating away and no content yet, show skeleton; otherwise keep rendering existing form
    if (isStaleRender && !hasFormContent) {
        return <FormSkeleton variant={entityType} />
    }

    if (loading && !hasFormContent) {
        return <FormSkeleton variant={entityType} />
    }

    // Only render error message if an actual error string was returned from the API
    if (error && !hasFormContent) {
        return (
            <div className="p-6 text-center text-destructive">
                {error}
            </div>
        )
    }

    if (!meta) {
        return <FormSkeleton variant={entityType} />
    }

    if (isNew && !supportsCreate) {
        return (
            <div className="flex h-full items-center justify-center p-6">
                <div className="max-w-md rounded-md border bg-card p-6 text-center shadow-sm">
                    <h1 className="text-sm font-semibold text-foreground">Создание недоступно</h1>
                    <p className="mt-2 text-sm text-muted-foreground">
                        {copyFromId ? "Копирование этого документа недоступно." : "Создание этого документа недоступно."}
                    </p>
                    <Button className="mt-4" variant="outline" onClick={() => router.push(listPath)}>
                        Вернуться к списку
                    </Button>
                </div>
            </div>
        )
    }

    // The status field offers the statuses a transition from the stored one reaches.
    const storedStatus = !isNew && meta.statuses ? formState.serverSnapshot?.[meta.statuses.field] : undefined
    // A stored record stays a group or an item: the switch is offered only when
    // creating, and a stored group shows a badge. isFolder stays in the payload.
    const storedGroupOrItem = !isNew && !!meta.hierarchy
    const editableFields = meta.fields
        .filter((f) => !HIDDEN_FIELDS.has(f.name) && !hiddenFields.includes(f.name))
        .filter((f) => !(storedGroupOrItem && f.name === "isFolder"))
        .map((f) => withReachableStatuses(f, meta.statuses, typeof storedStatus === "string" ? storedStatus : undefined))
    const tableParts = meta.tableParts ?? []
    const layout = planFormLayout({ kind: entityType, fields: editableFields, partCount: tableParts.length, accepted: formRequestFields,
        // The field a list colours as the status, too.
        statusField: isDocument ? meta.statuses?.field ?? "status" : undefined })
    // The server fills these on saving: a new record has nothing to tell yet.
    const details = isNew ? layout.details.filter(({ name }) => formData[name] !== undefined && formData[name] !== null && formData[name] !== "") : layout.details
    // The server counts the totals: they are of the lines and the terms last saved.
    const totalsStale = isNew || formState.dirty && Object.keys(formData).some((name) =>
        formData[name] !== formState.serverSnapshot?.[name] && ![...layout.header, ...layout.wide].some((field) => field.name === name))
    // A document with lines: the lines get the screen, the requisites step aside.
    const partsFill = isDocument && tableParts.length > 0
    const activeTab = activePart ?? tableParts[0]?.name ?? DETAILS_TAB
    // M7: autoFocus on the first editable non-boolean field of a new entity, in layout order
    const firstEditable = isNew && !formReadOnly
        ? [...layout.header, ...layout.groups.flatMap((group) => group.fields), ...layout.wide]
            .find((f) => isWritableField(f, formRequestFields) && f.type !== "boolean")?.name
        : undefined

    const readOnlyText = (field: FieldDef) => {
        const money = field.type === "money" && currency ? moneyText(formData[field.name], currency.scale) : ""
        return money && currency ? `${formatSummaryNumber(money.replace(",", "."))} ${currency.code}` : displayValue(field, formData[field.name])
    }

    const renderFieldBlock = (field: FieldDef, forceReadOnly = false) => {
        // Server-owned values read as text, not as inputs that look editable;
        // a reference keeps its picker for the display name and navigation.
        const ownReadOnly = forceReadOnly && renderField
            ? renderField(field, { value: formData[field.name], values: formData, onChange: () => undefined, readOnly: true })
            : undefined
        const value = formData[field.name]
        const emptyReference = field.type === "reference" && (value === undefined || value === null || value === "")
        if (forceReadOnly && ownReadOnly === undefined && (field.type !== "reference" && field.type !== "typed_ref" || emptyReference)) {
            return (
                <div key={field.name} data-field={field.name}>
                    <p className="text-xs text-muted-foreground" title={field.calc ? `Рассчитывается: ${formulaLabel(field.calc, meta?.fields ?? [], meta?.tableParts ?? [])}` : undefined}>
                        {field.label || field.name}
                        {field.calc && <span className="ml-1 font-serif italic text-muted-foreground/70" aria-label="рассчитывается">ƒ</span>}
                    </p>
                    <p className="mt-1 break-words text-sm">{readOnlyText(field)}</p>
                </div>
            )
        }
        const writeOnlyModified = Object.prototype.hasOwnProperty.call(formData, field.name)
        const writeOnlyConfigured = formData[`${field.name}Configured`] === true
        const locked = (awaitingScale && field.type === "money")
            || (field.name === currencyField?.name && currencyLocked)
        const fieldReadOnly = formReadOnly || forceReadOnly
        const wide = isWideField(field)
        const fieldError = fieldErrors[field.name]
        const errorId = fieldError ? `${field.name}-error` : undefined
        const renderDefault = () => fieldToInput(
            field,
            formData[field.name],
            handleFieldChange,
            locked,
            fieldReadOnly,
            field.name === firstEditable,
            writeOnlyConfigured,
            currency,
            field.name === "code" ? codePlaceholder(meta?.code)
                : isDocument && field.name === "number" ? codePlaceholder({ source: "series" }) : undefined,
            parentPicker,
            errorId,
            (name, endpoint, typed) => createReference({ field: name }, endpoint, typed),
            fieldOwner(field, meta.fields, formData),
        )
        return (
            <div key={field.name} className={cn(wide && "md:col-span-2",
                // The type and the object of a composite reference need two of the narrow columns.
                partsFill && field.type === "typed_ref" && (field.allowedRefTypes?.length ?? 0) > 1 && "[@container(min-width:28rem)]:col-span-2")} data-field={field.name} onBlur={() => handleBlur(field.name, formData)}>
                <Label htmlFor={field.name} className="text-xs text-muted-foreground">
                    {field.label || field.name}
                    {field.required && !fieldReadOnly && <>{" "}<span className="text-destructive">*</span></>}
                </Label>
                <div className="mt-1">
                    {renderField?.(field, {
                        value: formData[field.name],
                        values: formData,
                        onChange: (value) => handleFieldChange(field.name, value),
                        readOnly: fieldReadOnly || locked || !!field.readOnly,
                        renderDefault,
                    }) ?? renderDefault()}
                </div>
                {fieldError && <FieldError id={errorId} className="mt-1 text-xs">{fieldError}</FieldError>}
                {currencyError && field.name === currencyField?.name && (
                    <div className="flex items-center gap-2">
                        <p role="alert" className="text-xs text-destructive">{currencyError}</p>
                        <Button type="button" variant="link" size="sm" onClick={retryCurrency}>Повторить</Button>
                    </div>
                )}
                {moneyError && invalidHeader.includes(field.name) && <p role="alert" className="text-xs text-destructive">{moneyError}</p>}
                {field.writeOnly && (
                    <div className="mt-1 flex items-center justify-between gap-3">
                        <p className="text-xs text-muted-foreground" role="status">
                            {writeOnlyModified
                                ? formData[field.name] === ""
                                    ? "Ключ будет очищен после записи."
                                    : writeOnlyConfigured
                                        ? "Ключ будет заменён после записи."
                                        : "Ключ будет сохранён после записи."
                                : writeOnlyConfigured
                                    ? "Ключ настроен. Сохранённое значение не отображается."
                                    : "Ключ не настроен."}
                        </p>
                        {writeOnlyConfigured && !writeOnlyModified && !fieldReadOnly && (
                            <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                disabled={saving}
                                onClick={() => handleFieldChange(field.name, "")}
                            >
                                Очистить
                            </Button>
                        )}
                    </div>
                )}
            </div>
        )
    }

    /** The lines the server gives a part of the document as the form holds it (AutoDocument.FillPart). */
    const fillPart = async (path: string, part: string): Promise<JsonObject[]> => {
        const body = requireHTTPContract("api", "POST", path).request?.parse({ document: pickDocument(path, meta.fields, formData) })
        const filled = await apiFetch<JsonObject>(path, { method: "POST", body: JSON.stringify(body) })
        return z.array(jsonObjectSchema).parse(filled[part] ?? [])
    }

    /** Changes parts from outside their grids; a draft that moved on since the render stays as it is. */
    const changeParts = (parts: string[], change: (rows: JsonObject[], part: string) => JsonObject[]) => {
        const snapshot = currentDraft()
        if (snapshot.conflict || saving || refreshing || snapshot.revision !== formState.revision ||
            !parts.every(part => tablePartFields[part] && tableParts.some(tp => tp.name === part))) return
        for (const part of parts) {
            const existing = snapshot.draft[part]
            handleFieldChange(part, change(Array.isArray(existing) ? existing.filter(isRow) : [], part))
            setActivePart(part)
        }
    }
    const appendRows = (rows: Record<string, JsonObject[]>) =>
        changeParts(Object.keys(rows).filter(part => rows[part].length > 0), (existing, part) => [...existing, ...rows[part]])

    const partContent = (tp: (typeof tableParts)[number]) => renderPart?.(tp, {
        rows: Array.isArray(formData[tp.name]) ? (formData[tp.name] as JsonValue[]).filter(isRow) : [],
        append: formReadOnly || saving || !tablePartFields[tp.name] ? undefined : rows => appendRows({ [tp.name]: rows }),
    })
    /** The rows of a part, beside its own content when the form gives any. */
    const placeEditor = (tp: (typeof tableParts)[number], editor: React.ReactNode) => {
        const content = partContent(tp)
        return content ? (
            <div className="flex min-h-0 flex-1 flex-col gap-4 xl:flex-row">
                <div className="min-w-0 xl:basis-1/2">{content}</div>
                <div className="flex min-h-56 min-w-0 flex-1 flex-col">{editor}</div>
            </div>
        ) : editor
    }

    const activeTablePart = tableParts.find((tp) => tp.name === activeTab)
    // «Сведения» has no lines, so the form shows it with the requisites.
    const linesOnly = partsFill && linesExpanded && !!activeTablePart
    const activeContent = !!activeTablePart && !!partContent(activeTablePart)

    const renderTablePart = (tp: (typeof tableParts)[number], bare: boolean) => (
        <React.Fragment key={tp.name}>
            {moneyError && invalidLine?.part.name === tp.name && (
                <p role="alert" className="text-xs text-destructive">Строка {invalidLine.index + 1}, {invalidLine.col.label ?? invalidLine.col.name}. {moneyError}</p>
            )}
            {placeEditor(tp, (
                <TablePartEditor
                    part={awaitingScale ? {
                        ...tp, columns: tp.columns.map(col => col.type === "money" ? { ...col, readOnly: true } : col),
                    } : tp}
                    rows={lineMoney.find(entry => entry.part.name === tp.name)?.rows ?? []}
                    writable={tablePartFields[tp.name] ?? null}
                    readOnly={formReadOnly}
                    disabled={saving}
                    hiddenColumns={hiddenColumns[tp.name]}
                    bare={bare}
                    fill={partsFill}
                    expanded={linesOnly}
                    onExpandedChange={partsFill ? setLinesExpanded : undefined}
                    onChange={(rows) => handleFieldChange(tp.name, rows)}
                    renderInput={(column, value, onChange) => fieldToInput(column, value, (_, next) => onChange(next), saving, false)}
                    widthsKey={`${entityName}.${tp.name}`}
                    focusRequest={lineFocus?.part === tp.name ? lineFocus : null}
                    currencyId={currencyField ? String(formData[currencyField.name] ?? "") : ""}
                    currency={currency}
                    pick={tp.pickColumns?.length ? {
                        columns: tp.pickColumns, path: `${basePath}/pick-columns/${tp.name}`, isNew,
                        version: Number(formData.version ?? 0), document: pickDocument(`${basePath}/pick-columns/${tp.name}`, meta.fields, formData),
                    } : undefined}
                    serverFill={tp.fillLabel ? { label: tp.fillLabel, load: () => fillPart(`${basePath}/fill/${tp.name}`, tp.name) } : undefined}
                    ownerOf={(column) => fieldOwner(column, meta.fields, formData)}
                    onCreateReference={(line, column, endpoint, name) => createReference({ field: column, part: { name: tp.name, line } }, endpoint, name)}
                    createdReference={createdToken && created?.created && created.target.part?.name === tp.name
                        ? { token: createdToken, line: created.target.part.line, column: created.target.field, ...created.created } : null}
                    onTakeCreated={takeCreated}
                />
            ))}
        </React.Fragment>
    )
    const title = isNew
        ? (tabTitle ?? entityLabel)
        : (meta.presentation?.singular ?? entityName)

    // ── Build document status badge ──────────────────────────────────────
    const hasReasonedActions = meta.actions?.some((action) => action.input?.kind === "reasonedDecision")
    // A document waiting for a decision, or refused one, says so in its own badge.
    const decided = hasReasonedActions && (formData.status === "rejected" || formData.status === "pending_approval")
    const stage = !isNew && !decided && layout.status && formData[layout.status.name] ? displayValue(layout.status, formData[layout.status.name]) : undefined
    const postingState = isDocument && !isNew && !decided
        // A document kept only for the record has nothing to finish.
        ? documentState(formData, hasDocCapability("update") || hasDocCapability("post"))
        : undefined
    const docStatus = isDocument
        ? isNew || !decided
            ? undefined
            : formData.status === "rejected"
                ? { label: "Отклонён", variant: "destructive" as const }
                : { label: "Ожидает решения", variant: "outline" as const }
        : storedGroupOrItem && formData.isFolder === true
            ? { label: "Группа", variant: "outline" as const }
            : undefined

    const customFormActions = (meta.actions ?? [])
        .filter(isFormToolbarAction)
        .filter((action) => isActionAllowedInState(action, formData.status))

    // ── Build toolbar props based on entity type and capabilities ───────
    const canSaveCurrent = !formReadOnly
    const canPostCurrent = canPost && !formData.posted
    const canUnpostCurrent = canUnpost && !!formData.posted
    const supportsPostCurrent = supportsPost && !formData.posted
    const supportsUnpostCurrent = supportsUnpost && !!formData.posted

    const showsPost = canPostNew || supportsPostCurrent
    const postDisabled = saving || !(canPostNew || canPostCurrent)
    const postDocument = (closeAfter: boolean) => canPostNew ? handleSave(closeAfter, true) : postCurrentDocument(closeAfter)
    const toolbarPrimaryAction = showsPost
        ? {
            label: saving ? "Сохранение…" : "Провести и закрыть",
            variant: "default" as const,
            onClick: () => postDocument(true),
            disabled: postDisabled,
        }
        : supportsSaveCurrent
            ? {
                label: saving ? "Сохранение…" : returnsRecord ? "Записать и выбрать" : "Записать и закрыть",
                onClick: () => handleSave(true),
                disabled: saving || !canSaveCurrent,
            }
            : undefined

    const toolbarSecondaryActions = [
        ...(supportsSaveCurrent ? [{ label: "Записать", onClick: () => handleSave(false), disabled: saving || !canSaveCurrent }] : []),
        ...(showsPost ? [{ label: "Провести", onClick: () => postDocument(false), disabled: postDisabled }] : []),
        ...(supportsUnpostCurrent ? [{ label: "Отменить проведение", onClick: handleUnpost, disabled: saving || !canUnpostCurrent }] : []),
        ...customFormActions.map((action) => ({
            label: action.label,
            onClick: () => requestCustomAction(action),
            disabled: saving || decision.busy || decision.pending || (action.input?.kind === "reasonedDecision" && (loading || refreshing || !!error || !actionAvailability?.[action.key]?.allowed)),
        })),
    ]

    // Documents this one fills, for this user; each opens as a new form.
    const basisTargets = isDocument && !isNew && id ? availableBasisTargets(meta.createBasedOn, options, permissions.has) : []

    const openBasis = (target: { routePrefix: string }) => router.push(
        `${buildEntityUrlByRoute(target.routePrefix, "document", undefined, "new")}?basisType=${encodeURIComponent(meta.key)}&basisId=${encodeURIComponent(id ?? "")}`,
    )

    const toolbarExtraMenuItems = [
        ...(!isNew ? [{ label: "Обновить", icon: RefreshCw, onClick: requestReload, disabled: saving || refreshing }] : []),
        ...(supportsSetDeletionMark ? [{
            label: formData.deletionMark ? "Снять пометку удаления" : "Пометить на удаление",
            icon: formData.deletionMark ? ArchiveRestore : Trash2,
            onClick: handleToggleDeletionMark,
            destructive: !formData.deletionMark,
            disabled: saving || !canSetDeletionMark,
        }] : []),
    ]

    const fieldGrid = partsFill ? DENSE_FIELD_GRID : "grid grid-cols-1 gap-x-6 gap-y-4 md:grid-cols-2"
    // Without a heading of its own the first group continues the number and the date.
    const joinedGroup = partsFill && layout.groups[0] && !layout.groups[0].title ? layout.groups[0] : undefined
    const wideFields = layout.wide.length > 0 && (
        <div className={cn("grid grid-cols-1 gap-y-4", partsFill && "min-w-0 max-w-6xl md:flex-1")} data-form-zone="wide">
            {layout.wide.map((field) => renderFieldBlock(field))}
        </div>
    )
    const totalsHint = isNew ? "Рассчитается при записи" : "Пересчитается при записи"
    // What closes a document with lines: the comment and, under the lines' own totals, what it comes to.
    const closingRow = (wideFields || layout.totals.length > 0) && (
        <div className={cn("flex shrink-0 flex-col gap-x-8 gap-y-3 md:flex-row md:items-end", linesOnly && "hidden")} data-covered>
            {wideFields}
            {layout.totals.length > 0 && (
                <div className="flex flex-wrap justify-end gap-x-8 gap-y-3 text-right md:ml-auto" data-form-zone="totals">
                    {layout.totals.map((field) => (
                        <div key={field.name} data-field={field.name} data-stale={totalsStale || undefined} title={totalsStale ? totalsHint : undefined}>
                            <p className="text-xs text-muted-foreground">
                                {field.label || field.name}
                                {totalsStale && <span className="md:sr-only">. {totalsHint}</span>}
                            </p>
                            <p className={cn("mt-1 text-lg font-semibold leading-8 tabular-nums", totalsStale && "text-muted-foreground")}>
                                {isNew || !currency ? "—" : readOnlyText(field)}
                            </p>
                        </div>
                    ))}
                </div>
            )}
        </div>
    )
    const detailsSection = details.length > 0 && layout.partsMode === "inline" && (
        <section aria-label={DETAILS_TITLE} className="space-y-3" data-form-zone="details">
            <h3 className="border-b pb-1 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{DETAILS_TITLE}</h3>
            <div className={fieldGrid}>{details.map((field) => renderFieldBlock(field, true))}</div>
        </section>
    )

    return (
        <div className={hasFormContent ? "relative flex h-full flex-col" : "relative flex h-full flex-col animate-skeleton-fade-in"}>
            {error && (
                <Alert variant="destructive">
                    <AlertDescription>{error}</AlertDescription>
                </Alert>
            )}
            {formState.conflict && (
                <Alert variant="destructive">
                    <AlertTitle>Данные на сервере изменились</AlertTitle>
                    <AlertDescription>
                        Пока вы вносили изменения, эти данные записал кто-то ещё. Ваш ввод остался в форме, но записать его нельзя: сначала обновите карточку, введённое при этом пропадёт.
                    </AlertDescription>
                    <Button type="button" variant="outline" size="sm" className="mt-1 justify-self-start text-foreground" onClick={requestReload} disabled={saving || refreshing}>Обновить</Button>
                </Alert>
            )}
            {meta?.restoresSequence && !isNew && id && (
                <SequenceStateAlert key={`${id}:${String(formData.version)}:${String(formData.posted)}`} documentPath={`${basePath}/${id}`} />
            )}
            {refreshing && (
                <div className="pointer-events-none absolute inset-x-0 top-0 z-20 h-px bg-primary/60" />
            )}
            <FormToolbar
                title={title}
                status={docStatus}
                documentState={postingState}
                stage={stage}
                primaryAction={toolbarPrimaryAction}
                secondaryActions={toolbarSecondaryActions}
                extraMenuItems={toolbarExtraMenuItems.length > 0 ? toolbarExtraMenuItems : undefined}
                menuButtons={id && (
                    <>
                        {basisTargets.length > 0 && (
                            <CreateBasedOnButton targets={basisTargets} disabled={saving || refreshing} onCreate={openBasis} />
                        )}
                        {canPrint && <PrintMenuButton documentType={routePrefix} documentId={id} />}
                        {!isNew && meta.attachments && <ObjectFilesButton objectPath={`${basePath}/${id}`} version={String(formData.version)} />}
                    </>
                )}
                toolbarIcons={!isNew ? [
                    ...(formData.posted && canShowMovements ? [{
                        icon: <ArrowRightLeft className="h-3.5 w-3.5" />,
                        title: "Движения документа",
                        onClick: () => router.push(`${buildEntityUrlByRoute(routePrefix, "document", id)}/movements`),
                    }] : []),
                    ...(canShowRelatedDocuments ? [{
                        icon: <Network className="h-3.5 w-3.5" />,
                        title: "Связанные документы",
                        onClick: () => router.push(`${buildEntityUrlByRoute(routePrefix, "document", id)}/related`),
                    }] : []),
                    ...(meta.history || meta.statuses ? [{
                        icon: <History className="h-3.5 w-3.5" />,
                        title: "История",
                        onClick: () => router.push(`${buildEntityUrlByRoute(routePrefix, entityType, id)}/history`),
                    }] : []),
                ] : undefined}
                backHref={listPath}
                backTargetId={id === "new" ? undefined : id}
            />

            {isDocument && !formReadOnly && renderDraftActions?.({
                id: isNew ? undefined : id, draft: formData, dirty: formState.dirty,
                busy: saving || refreshing || formState.conflict,
                appendRows: formReadOnly ? undefined : appendRows,
                save: () => { if (canSaveCurrent) void handleSave() },
                reload: requestReload,
            })}
            {id && isDocument && formState.serverSnapshot && renderDocumentActions?.({
                id, saved: formState.serverSnapshot, draft: formData, currency: currency ?? null,
                busy: saving || refreshing || formState.conflict, dirty: formState.dirty,
                appendRows: formReadOnly ? undefined : appendRows,
                updateRows: formReadOnly ? undefined : (part, change) => changeParts([part], existing => existing.map(change)),
                postWith: canRepost && !formReadOnly ? changes => {
                    if (currentDraft().conflict || saving || refreshing || !validateAll(currentDraft().draft)) return
                    void postCurrentDocument(false, changes)
                } : undefined,
                basedOn: basisTargets.map(target => ({ ...target, open: () => openBasis(target) })),
            })}
            {/* The form's content keeps the panel's width (Radix lays the viewport's
                content out as a table that grows to its widest child), so a wide
                table part scrolls sideways inside its own frame, not the page.
                A document's lines are its main content: its requisites go in up to
                four columns, the lines take the height left, the comment and the
                total close the form. The page scrolls only when the lines would get too little. */}
            <ScrollArea className={cn("flex-1 [&_[data-radix-scroll-area-viewport]>div]:!min-w-0", partsFill
                ? "[&_[data-radix-scroll-area-viewport]>div]:!flex [&_[data-radix-scroll-area-viewport]>div]:!min-h-full [&_[data-radix-scroll-area-viewport]>div]:!flex-col"
                : "[&_[data-radix-scroll-area-viewport]>div]:!block")}>
                <div ref={contentRef} className={partsFill ? "flex flex-1 flex-col gap-4 px-6 py-4" : "p-6"}>
                    {/* Hidden, not unmounted: a field keeps what is typed in it. */}
                    <div className={partsFill ? cn("max-w-6xl space-y-4 [container-type:inline-size]", linesOnly && "hidden") : "max-w-3xl space-y-6"} data-covered>
                        {hasReasonedActions && formData.status === "pending_approval" && customFormActions.some((action) => !actionAvailability?.[action.key]?.allowed) && <Alert>
                            <AlertTitle>Ограничения принятия решения</AlertTitle>
                            <AlertDescription>{customFormActions.filter((action) => !actionAvailability?.[action.key]?.allowed).map((action) => <p key={action.key}>{action.label}: {decisionUnavailableReason(actionAvailability?.[action.key])}</p>)}</AlertDescription>
                        </Alert>}
                        {hasReasonedActions && formData.decisionMode === "admin_self" && <Alert>
                            <AlertTitle>Решение принято автором-администратором</AlertTitle>
                            <AlertDescription>Без независимого оператора. Версия политики: {String(formData.decisionPolicyVersion)}.</AlertDescription>
                        </Alert>}
                        {hasReasonedActions && formData.decisionMode === "independent" && <Alert>
                            <AlertTitle>Независимое решение</AlertTitle>
                            <AlertDescription>Решение принято другим оператором. Версия политики: {String(formData.decisionPolicyVersion)}.</AlertDescription>
                        </Alert>}
                        {/* Auto-generated fields, placed by lib/form-layout */}
                        {joinedGroup ? (
                            <div className={fieldGrid}>
                                <div className="contents" data-form-zone="header">{layout.header.map((field) => renderFieldBlock(field))}</div>
                                <div className="contents" data-form-group={joinedGroup.key}>{joinedGroup.fields.map((field) => renderFieldBlock(field, !!field.calc))}</div>
                            </div>
                        ) : layout.header.length > 0 && (
                            <div className={fieldGrid} data-form-zone="header">
                                {layout.header.map((field) => renderFieldBlock(field))}
                            </div>
                        )}
                        {layout.groups.filter((group) => group !== joinedGroup).map((group) => (
                            <section key={group.key} aria-label={group.title} className="space-y-3" data-form-group={group.key}>
                                {group.title && <h3 className="border-b pb-1 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{group.title}</h3>}
                                <div className={fieldGrid}>
                                    {group.fields.map((field) => renderFieldBlock(field, !!field.calc))}
                                </div>
                            </section>
                        ))}
                        {!partsFill && wideFields}
                        {detailsSection}
                    </div>

                    {/* Table parts take the full width of the form, as in 1C and SAP:
                        the header fields stay a readable column, the grid gets room
                        for its columns. */}
                    <div className={partsFill ? "contents" : "space-y-6"}>
                        {layout.partsMode === "inline" && (
                            <>
                                <div className={partsFill ? cn("space-y-2", FILL_COLUMN) : "space-y-6"}>
                                    {tableParts.map((tp) => renderTablePart(tp, false))}
                                </div>
                                {partsFill && closingRow}
                            </>
                        )}
                        {layout.partsMode === "tabs" && (
                            <Tabs value={activeTab} onValueChange={setActivePart} data-form-zone="parts"
                                className={partsFill ? activeTab === DETAILS_TAB ? undefined : cn(FILL_COLUMN, activeContent && "md:basis-auto") : "mt-6"}>
                                <TabsList className={partsFill ? "shrink-0 self-start" : undefined}>
                                    {tableParts.map((tp) => {
                                        const count = Array.isArray(formData[tp.name]) ? (formData[tp.name] as JsonValue[]).length : 0
                                        return (
                                            <TabsTrigger key={tp.name} value={tp.name} className="gap-1.5">
                                                {tp.label || tp.name}
                                                <span className="tabular-nums text-muted-foreground">{count}</span>
                                                {partError === tp.name && <span className="h-1.5 w-1.5 rounded-full bg-destructive" aria-label="Есть ошибка" />}
                                            </TabsTrigger>
                                        )
                                    })}
                                    {details.length > 0 && (
                                        <TabsTrigger value={DETAILS_TAB} className="gap-1.5">
                                            {DETAILS_TITLE} <span className="tabular-nums text-muted-foreground">{details.length}</span>
                                        </TabsTrigger>
                                    )}
                                </TabsList>
                                {tableParts.map((tp) => (
                                    <TabsContent key={tp.name} value={tp.name}
                                        className={cn("mt-3", partsFill && "md:min-h-0 md:flex-1 md:flex-col md:data-[state=active]:flex")}>
                                        {renderTablePart(tp, true)}
                                    </TabsContent>
                                ))}
                                {details.length > 0 && (
                                    <TabsContent value={DETAILS_TAB} className="mt-3 grid max-w-3xl grid-cols-1 gap-x-6 gap-y-4 md:grid-cols-2">
                                        {details.map((field) => renderFieldBlock(field, true))}
                                    </TabsContent>
                                )}
                            </Tabs>
                        )}
                        {partsFill && layout.partsMode === "tabs" && closingRow}
                    </div>

                    {!isDocument && <SubordinateSections ownerKey={meta.key} ownerLabel={meta.presentation.singular} ownerId={isNew ? undefined : id} />}

                    {/* Entity-specific extensions (e.g. API keys, user access).
                        Rendered inside ScrollArea so they scroll with the form. */}
                    {appendContent && (
                        <div className={cn("mt-6 pb-8", linesOnly && "hidden")} data-covered>
                            {appendContent}
                        </div>
                    )}
                </div>
            </ScrollArea>

            <ReasonedDecisionDialog controller={decision} />
            <AlertDialog open={confirmReload} onOpenChange={setConfirmReload}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>Обновить карточку?</AlertDialogTitle>
                        <AlertDialogDescription>Несохранённые изменения будут заменены данными с сервера.</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>Отмена</AlertDialogCancel>
                        <AlertDialogAction onClick={() => { setConfirmReload(false); void refetchDoc(true).catch(() => undefined) }}>Обновить</AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    )
}
