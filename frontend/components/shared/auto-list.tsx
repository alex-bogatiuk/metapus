"use client"

import { useFieldMetadataRevision } from "@/stores/useOptionsStore"
import { hasDocumentCapability } from "@/lib/document-capabilities"
import type { JsonObject } from "@/lib/json-value"

/**
 * AutoList — metadata-driven list page generator.
 *
 * Thin wrapper over CatalogListPage that resolves columns and fetcher
 * from UIRegistry / backend metadata. Used as fallback when an entity
 * has no custom listComponent registered.
 *
 * Features (inherited from CatalogListPage):
 *   - DataTable with checkboxes, column resize, compact mode
 *   - Current-row focus on click (catalogs and documents)
 *   - Infinite scroll (ScrollSentinel)
 *   - FilterSidebar (metadata-driven)
 *   - Column Chooser (metadata catalog + overlay presentation)
 *   - Enum labels via the enumEntity column marker: plain text, framed only for a document's status
 */

import React, { useMemo, useCallback, useEffect, useState } from "react"
import { Ban, CircleCheck, Circle } from "lucide-react"
import { api, apiFetch, readCachedMetaEntity } from "@/lib/api"
import { camelToSnake } from "@/lib/filter-utils"
import {
    formatCellValue,
    getFieldValue,
    listKeyForField,
    mapFieldType,
    mergeListColumns,
    resolveDefaultVisibleKeys,
    SYSTEM_FIELDS_SKIP,
    type MetadataField,
} from "@/lib/metadata-columns"
import { normalizeListFields } from "@/lib/list-projection"
import { isPartnerType, withCardKeys, type ListCardHints } from "@/lib/list-card"
import { useIsMobile } from "@/hooks/use-mobile"
import { entityRegistry, type AutoListColumn } from "@/lib/entity-registry"
import { registerFromMetadata } from "@/lib/entity-registry-defaults"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useEnumFormatter } from "@/hooks/useEntityFiltersMeta"
import { CatalogListPage, type CatalogListViewsConfig } from "@/components/shared/catalog-list-page"
import { FadeText } from "@/components/ui/fade-text"
import { DataTableSkeleton } from "@/components/shared/data-table-skeleton"
import { createTabStateKey } from "@/stores/useTabStateStore"
import type { ListPageWindow } from "@/lib/list-window"
import type { Column } from "@/components/shared/data-table"
import type { CursorListParams, CursorListResponse } from "@/types/common"
import { buildListQS } from "@/lib/api"
import type { DocumentCapabilities } from "@/types/metadata"
import type * as Contract from "@/types/generated/http-contracts"
import { buildEntityUrlByRoute } from "@/lib/entity-url"

/** Dynamic row type: always has `id`, all other fields are unknown. */
type DynamicRow = JsonObject & { id: string }
const windowState = createTabStateKey<ListPageWindow<DynamicRow>>("autoList.window")

interface AutoListProps {
    additionalColumns?: AutoListColumn[]
    additionalFilterFields?: readonly import("@/components/shared/filter-config-dialog").FilterFieldMeta[]
    transformParams?: (params?: CursorListParams) => CursorListParams | undefined
    /** PascalCase entity name (e.g. "Vehicle") */
    entityName: string
    /** Entity type for path construction */
    entityType: "catalog" | "document"
    /** Route prefix for API and navigation */
    routePrefix: string
    renderSelectionPanel?: (item: DynamicRow | null, refresh: () => void) => React.ReactNode
}


/**
 * Converts AutoListColumn[] to Column<Record<string, unknown>>[]
 * with enum label resolution via useEnumFormatter.
 */
function useResolvedColumns(
    rawColumns: AutoListColumn[],
    /** The document's status: the one enum that stays framed, to be found at a glance. */
    statusKey?: string,
): Column<DynamicRow>[] {
    // Collect unique enumEntity values for batch resolution
    const enumEntities = useMemo(
        () => [...new Set(rawColumns.filter(c => c.enumEntity).map(c => c.enumEntity!))],
        [rawColumns],
    )

    // Create formatters for each unique enum entity
    // (useEnumFormatter is called per entity — safe because enumEntities is stable)
    const formatEnum0 = useEnumFormatter(enumEntities[0] ?? "")
    const formatEnum1 = useEnumFormatter(enumEntities[1] ?? "")
    const formatEnum2 = useEnumFormatter(enumEntities[2] ?? "")

    const formatters = useMemo(() => {
        const map = new Map<string, (key: string, value: string) => string>()
        if (enumEntities[0]) map.set(enumEntities[0], formatEnum0)
        if (enumEntities[1]) map.set(enumEntities[1], formatEnum1)
        if (enumEntities[2]) map.set(enumEntities[2], formatEnum2)
        return map
    }, [enumEntities, formatEnum0, formatEnum1, formatEnum2])

    return useMemo(() =>
        rawColumns.map((col): Column<DynamicRow> => {
            // Priority 1: explicit render function
            if (col.render) {
                return {
                    key: col.key,
                    label: col.label,
                    sortable: col.sortable,
                    width: col.width,
                    minWidth: col.minWidth,
                    align: col.align,
                    className: col.className,
                    filterKey: col.filterKey,
                    render: col.render,
                    summary: col.summary,
                    requiredFields: col.requiredFields,
                    kind: col.type,
                }
            }

            // Priority 2: enumEntity → the resolved label
            if (col.enumEntity) {
                const fmt = formatters.get(col.enumEntity)
                return {
                    key: col.key,
                    label: col.label,
                    sortable: col.sortable,
                    width: col.width ?? 120,
                    filterKey: col.filterKey,
                    requiredFields: col.requiredFields,
                    kind: "string",
                    render: (item) => {
                        const raw = String(getFieldValue(item, col.key) ?? "")
                        const label = fmt ? fmt(col.key, raw) : raw
                        if (col.key === statusKey) return (
                            <span className="inline-flex items-center rounded-md border border-border px-2 py-0.5 text-[10px] font-semibold">{label}</span>
                        )
                        return (
                            <FadeText
                                className="text-xs text-muted-foreground"
                                // The full text as a hint, only while the column cuts it.
                                onMouseEnter={(event) => {
                                    const cell = event.currentTarget
                                    cell.title = cell.dataset.overflow ? label : ""
                                }}
                            >
                                {label || "—"}
                            </FadeText>
                        )
                    },
                }
            }

            // Priority 3: type-based formatting
            return {
                key: col.key,
                label: col.label,
                sortable: col.sortable,
                width: col.width,
                minWidth: col.minWidth,
                align: col.align,
                className: col.className,
                filterKey: col.filterKey,
                summary: col.summary,
                requiredFields: col.requiredFields,
                kind: col.type ?? "string",
                render: (item) => {
                    const value = getFieldValue(item, col.key)
                    return React.createElement("span", {
                        className: "text-xs",
                    }, formatCellValue(value, col.type ?? "string", item))
                },
            }
        }),
    [rawColumns, formatters, statusKey])
}

export default function AutoList({ entityName, entityType, routePrefix, renderSelectionPanel, additionalColumns, additionalFilterFields, transformParams }: AutoListProps) {
    // Ensure entity registry is populated from metadata store (idempotent)
    registerFromMetadata()

    // Resolve UIRegistry entry (contains column overlays, entityKey, etc.)
    const regEntry = entityRegistry.getByRoute(routePrefix)
    const registeredKey = useMetadataStore(state => state.byName[entityName]?.key ?? state.byRoute[routePrefix]?.key)
    const entityKey = registeredKey ?? regEntry?.entityKey ?? entityName
    const metadataRevision = useFieldMetadataRevision()
    const owner = useMetadataStore((state) => state.byKey[entityKey]?.owner ?? state.byRoute[routePrefix]?.owner)

    const [metadata, setMetadata] = useState<{
        revision: number
        entityName: string
        fields: MetadataField[]
        disabledFields?: string[]
        statuses?: Contract.MetadataStatusModelDef
        listProjection?: boolean
        failed: boolean
    } | null>(null)

    useEffect(() => {
        let cancelled = false
        // Both consumers share the metadata promise, including during StrictMode replay.
        void api.meta.getFilters(entityKey).catch(() => undefined)
        api.meta.getEntity(entityName)
            .then((meta) => {
                if (cancelled) return
                setMetadata({
                    revision: metadataRevision, entityName,
                    fields: meta.fields ?? [],
                    disabledFields: meta.disabledFields,
                    statuses: meta.statuses,
                    listProjection: meta.listProjection,
                    failed: false,
                })
            })
            .catch(() => {
                if (!cancelled) {
                    setMetadata({ revision: metadataRevision, entityName, fields: [], failed: true })
                }
            })
        return () => { cancelled = true }
    }, [entityName, entityKey, metadataRevision])

    const cached = readCachedMetaEntity(entityName)
    const effectiveMetadata = (metadata?.entityName === entityName && metadata.revision === metadataRevision)
        ? metadata
        : (cached ? { entityName, fields: cached.fields ?? [], disabledFields: cached.disabledFields, statuses: cached.statuses, listProjection: cached.listProjection, failed: false } : null)

    const metaFields = effectiveMetadata?.fields ?? null
    const disabledFields = effectiveMetadata?.disabledFields
    const metaStatuses = effectiveMetadata?.statuses
    const metaFailed = effectiveMetadata?.failed ?? false

    const rawColumns = useMemo<AutoListColumn[]>(() => {
        if (metaFields) {
            return mergeListColumns({
                pairAnyUnit: entityType === "document",
                fields: metaFields,
                disabledFields,
                overlay: [...(regEntry?.listColumns ?? []), ...(additionalColumns ?? [])],
                entityName,
            })
        }
        if (metaFailed && regEntry?.listColumns?.length) {
            return regEntry.listColumns
        }
        if (metaFailed) {
            return [
                { key: "code", label: "Код", sortable: true, width: 120 },
                { key: "name", label: "Наименование", sortable: true },
            ]
        }
        return []
    }, [metaFields, disabledFields, metaFailed, regEntry, entityName, entityType, additionalColumns])

    const statusKey = entityType === "document" ? metaStatuses?.field ?? "status" : undefined
    // The columns with counterparties, in the entity's order: a document is told by its counterparty on a phone.
    const partnerKeys = useMemo(
        () => entityType === "document" ? (metaFields ?? []).filter((field) => isPartnerType(field.referenceType)).map(listKeyForField) : [],
        [entityType, metaFields],
    )
    const phone = useIsMobile()
    const defaultVisibleKeys = useMemo(
        () => {
            const keys = resolveDefaultVisibleKeys(regEntry?.defaultVisibleKeys, rawColumns, entityType)
            return phone && entityType === "document" ? withCardKeys(keys, rawColumns, partnerKeys, statusKey) : keys
        },
        [regEntry?.defaultVisibleKeys, rawColumns, entityType, phone, partnerKeys, statusKey],
    )
    const card = useMemo<ListCardHints<DynamicRow> | undefined>(() => {
        if (entityType !== "document") return undefined
        const labels = new Map(metaStatuses?.values.map(({ value, label }) => [value, label]))
        return {
            title: [...partnerKeys, "number"],
            badge: regEntry?.cardBadge,
            status: statusKey,
            statusLabel: statusKey ? (item) => labels.get(String(getFieldValue(item, statusKey) ?? "")) ?? "" : undefined,
        }
    }, [entityType, partnerKeys, regEntry?.cardBadge, statusKey, metaStatuses])

    // Convert to DataTable Column[] with enum resolution
    const columns = useResolvedColumns(rawColumns, statusKey)

    // Build generic fetcher from entityType + routePrefix
    const prepareQuery = useCallback((params?: CursorListParams) => {
            const query = transformParams ? transformParams(params) : params
            const filter = owner && query?.filter
                ? query.filter.map((item) => item.field === "owner_id" ? { ...item, field: "ownerId" } : item)
                : query?.filter
            return { ...query, filter }
        }, [owner, transformParams])
    const fetcher = useCallback(
        (params?: CursorListParams) => {
            const basePath = entityType === "catalog" ? `/catalog/${routePrefix}` : `/document/${routePrefix}`
            return apiFetch<CursorListResponse<DynamicRow>>(`${basePath}${buildListQS(prepareQuery(params))}`)
        }, [entityType, routePrefix, prepareQuery],
    )

    // Resolve navigation paths
    const metaLabel = useMetadataStore(s => s.getLabel(entityKey, "plural"))
    const entityMetaByKey = useMetadataStore(s => s.getEntity(entityKey))
    const entityMetaByRoute = useMetadataStore(s => s.getEntityByRoute(routePrefix))
    const entitySummary = entityMetaByRoute ?? entityMetaByKey
    const supportsFieldProjection = Boolean(entitySummary?.listProjection || effectiveMetadata?.listProjection)
    const entityHierarchy = entitySummary?.hierarchy
    const extraTableFields = useMemo<readonly string[] | undefined>(() => {
        if (!supportsFieldProjection) return undefined
        const extra: string[] = []
        if (entityType === "catalog" && entityHierarchy) {
            extra.push("parentId")
            if (entityHierarchy.type === "groups_and_items") extra.push("isFolder")
        }
        return extra.length > 0 ? extra : undefined
    }, [supportsFieldProjection, entityType, entityHierarchy])
    const documentCapabilities: DocumentCapabilities | undefined = entityType === "document"
        ? entitySummary?.capabilities
        : undefined
    const title = metaLabel || entityName

    // Status icons (documents) and deletion mark styling (documents and catalogs)
    const isDocument = entityType === "document"
    const canCreate = !isDocument || hasDocumentCapability(documentCapabilities, "create")

    const renderPrefix = useMemo(() => {
        if (!isDocument) return undefined
        const posts = !documentCapabilities || hasDocumentCapability(documentCapabilities, "post") || hasDocumentCapability(documentCapabilities, "update")
        return function DocumentStatusIcon(item: DynamicRow) {
            if (item.deletionMark) return React.createElement(Ban, { className: "h-4 w-4 text-destructive" })
            if (item.posted) return React.createElement(CircleCheck, { className: "h-4 w-4 text-success" })
            // A document kept only for the record is never posted.
            return posts ? React.createElement(Circle, { className: "h-4 w-4 text-muted-foreground" }) : null
        }
    }, [isDocument, documentCapabilities])

    const rowClassName = useMemo(() => {
        return (item: DynamicRow) =>
            item.deletionMark ? "opacity-60 line-through decoration-destructive/40" : undefined
    }, [])

    const apiBasePath = isDocument ? `/document/${routePrefix}` : `/catalog/${routePrefix}`

    const views = useMemo<CatalogListViewsConfig<DynamicRow> | undefined>(() => {
        if (!metaFields) return undefined
        const disabled = new Set(disabledFields ?? [])
        const activeFields = metaFields.filter((f) => !disabled.has(f.name) && !SYSTEM_FIELDS_SKIP.has(f.name))
        const statusFieldName = metaStatuses?.field

        // Documents have a date; a catalog's days are not what its list is about.
        const dateField = isDocument ? activeFields.find((f) => f.name === "date") ?? { name: "date", type: "datetime" } : undefined
        const amountField = activeFields.find((f) => f.type === "money")
        const subtitleField = activeFields.find(
            (f) =>
                f.name !== "number"
                && f.name !== "code"
                && f.name !== "name"
                && f.name !== statusFieldName
                && (f.type === "reference" || f.type === "string"),
        )

        const getTitle = (item: DynamicRow): string => {
            const primary = isDocument
                ? (getFieldValue(item, "number") ?? getFieldValue(item, "name"))
                : (getFieldValue(item, "name") ?? getFieldValue(item, "code"))
            const text = primary !== undefined && primary !== null ? String(primary) : ""
            return text || item.id
        }

        const subtitleKey = subtitleField ? listKeyForField(subtitleField) : undefined
        const getSubtitle = subtitleField && subtitleKey
            ? (item: DynamicRow): string | null => {
                const raw = getFieldValue(item, subtitleKey) ?? getFieldValue(item, subtitleField.name)
                const formatted = formatCellValue(raw, mapFieldType(subtitleField.type), item)
                return formatted && formatted !== "—" ? formatted : null
            }
            : undefined

        const getDateText = dateField
            ? (item: DynamicRow): string | null => {
                const raw = getFieldValue(item, dateField.name)
                const formatted = formatCellValue(raw, "date", item)
                return formatted && formatted !== "—" ? formatted : null
            }
            : undefined

        const getAmountText = amountField
            ? (item: DynamicRow): string | null => {
                const raw = getFieldValue(item, amountField.name)
                const formatted = formatCellValue(raw, "money", item)
                return formatted && formatted !== "—" ? formatted : null
            }
            : undefined

        const statusLabelByValue = metaStatuses
            ? new Map(metaStatuses.values.map((v) => [v.value, v.label]))
            : null

        const baseTitleFields = isDocument ? ["number"] : ["name", "code"]
        const result: CatalogListViewsConfig<DynamicRow> = {}

        if (metaStatuses && metaStatuses.values.length > 0) {
            const kanbanFields: string[] = [...baseTitleFields, metaStatuses.field]
            if (subtitleKey) kanbanFields.push(subtitleKey)
            if (dateField) kanbanFields.push(dateField.name)
            if (amountField) kanbanFields.push(amountField.name, "currency")
            result.kanban = {
                statusFilterField: camelToSnake(metaStatuses.field),
                statuses: metaStatuses.values,
                getTitle,
                getSubtitle,
                getDate: getDateText,
                getAmount: getAmountText,
                requiredFields: supportsFieldProjection ? normalizeListFields(kanbanFields) : undefined,
            }
        }

        if (dateField) {
            const calendarFields: string[] = [...baseTitleFields, dateField.name]
            if (subtitleKey) calendarFields.push(subtitleKey)
            if (metaStatuses?.field) calendarFields.push(metaStatuses.field)
            result.calendar = {
                dateFilterField: camelToSnake(dateField.name),
                getDate: (item) => {
                    const raw = getFieldValue(item, dateField.name)
                    return typeof raw === "string" ? raw : null
                },
                getTitle,
                getSubtitle,
                getStatusLabel: metaStatuses
                    ? (item) => {
                        const raw = String(getFieldValue(item, metaStatuses.field) ?? "")
                        return statusLabelByValue?.get(raw) ?? (raw || null)
                    }
                    : undefined,
                requiredFields: supportsFieldProjection ? normalizeListFields(calendarFields) : undefined,
            }
        }

        return result.kanban || result.calendar ? result : undefined
    }, [metaFields, disabledFields, metaStatuses, isDocument, supportsFieldProjection])

    if (!metaFields && !metaFailed) {
        return <DataTableSkeleton />
    }

    return (
        <CatalogListPage
            config={{
                windowState,
                title,
                entityKey: entityMetaByKey?.key ?? entityMetaByRoute?.key ?? entityKey,
                createHref: canCreate ? buildEntityUrlByRoute(routePrefix, entityType, undefined, "new") : undefined,
                editHref: (item) => buildEntityUrlByRoute(routePrefix, entityType, item.id),
                columns,
                allColumns: columns,
                card,
                defaultVisibleKeys,
                defaultFilterKeys: regEntry?.defaultFilterKeys,
                additionalFilterFields,
                fetcher,
                prepareQuery,
                limit: 100,
                basePath: apiBasePath,
                periodField: isDocument ? "date" : undefined,
                renderPrefix,
                rowClassName,
                renderSelectionPanel,
                documentMode: isDocument ? { basePath: apiBasePath, capabilities: documentCapabilities } : undefined,
                views,
                supportsFieldProjection,
                extraTableFields,
                massEdit: !isDocument && !!metaFields?.some(field => field.massEdit && !disabledFields?.includes(field.name)),
            }}
        />
    )
}
