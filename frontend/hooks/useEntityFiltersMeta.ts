import { useFieldMetadataRevision } from "@/stores/useOptionsStore"
import { useCallback, useEffect, useMemo, useState } from "react"
import { api, readCachedMetaFilters } from "@/lib/api"
import { closedReferences, openReference as withReferenceFields } from "@/lib/filter-utils"
import type { FilterFieldMeta } from "@/types/filter"

type ReferenceFields = Record<string, FilterFieldMeta[]>

const NO_KEYS: readonly string[] = []

/** The nested references on the way to `keys` whose fields are already cached. */
function cachedReferences(entityName: string, keys: readonly string[]): ReferenceFields {
    const cached: ReferenceFields = {}
    for (const key of keys) {
        const names = key.split(".")
        for (let i = 2; i < names.length; i++) {
            const path = names.slice(0, i).join(".")
            const fields = readCachedMetaFilters(entityName, path)
            if (fields) cached[path] = fields
        }
    }
    return cached
}

/**
 * Fetches filter field metadata for a given entity from the backend.
 * This is the single source of truth for filter configuration —
 * the backend drives the structure, so adding a new field to the Go struct
 * + label map is enough; the frontend adapts automatically.
 *
 * The fields behind a nested reference ("Договор → Контрагент → …") come when
 * the user opens it (`openReference`) or a saved filter needs them.
 *
 * @param entityName - metadata registry name, e.g. "GoodsReceipt"
 * @param keys - the filters in use; the metadata loads until all are known
 */
export function useEntityFiltersMeta(entityName: string, retry = 0, keys: readonly string[] = NO_KEYS) {
    const metadataRevision = useFieldMetadataRevision()
    const initialEntityName = entityName.trim()
    const initialFieldsMeta = initialEntityName
        ? readCachedMetaFilters(initialEntityName)
        : undefined

    const token = JSON.stringify([entityName, metadataRevision, retry])
    const [loadedToken, setLoadedToken] = useState(token)
    const [ownFields, setFieldsMeta] = useState<FilterFieldMeta[]>(() => initialFieldsMeta ?? [])
    const [loading, setLoading] = useState(() => Boolean(initialEntityName) && initialFieldsMeta === undefined)
    const [error, setError] = useState<string | null>(null)
    const [opened, setOpened] = useState<Record<string, ReferenceFields>>(() => ({
        [token]: initialEntityName ? cachedReferences(initialEntityName, keys) : {},
    }))
    const [openError, setOpenError] = useState<{ token: string; message: string } | null>(null)

    useEffect(() => {
        let cancelled = false
        setLoadedToken(token)
        const normalizedEntityName = entityName.trim()

        if (!normalizedEntityName) {
            setFieldsMeta([])
            setLoading(false)
            setError(null)
            return () => { cancelled = true }
        }

        const cached = readCachedMetaFilters(normalizedEntityName)
        if (cached !== undefined) {
            setFieldsMeta(cached)
            setLoading(false)
            setError(null)
            return () => { cancelled = true }
        }

        async function fetchMeta() {
            setFieldsMeta([])
            setLoading(true)
            setError(null)
            try {
                const meta = await api.meta.getFilters(normalizedEntityName)
                if (!cancelled) {
                    setFieldsMeta(meta)
                }
            } catch (err) {
                if (!cancelled) {
                    setError(err instanceof Error ? err.message : "Failed to load filter metadata")
                }
            } finally {
                if (!cancelled) {
                    setLoading(false)
                }
            }
        }

        fetchMeta()
        return () => { cancelled = true }
    }, [entityName, metadataRevision, token])

    const current = loadedToken === token
    // A parent has a shorter path than the references behind it.
    const fieldsMeta = useMemo(() => Object.entries(opened[token] ?? {})
        .sort(([a], [b]) => a.length - b.length)
        .reduce((tree, [path, fields]) => withReferenceFields(tree, path, fields), current ? ownFields : []),
    [current, opened, ownFields, token])

    const openReference = useCallback(async (path: string) => {
        const fields = await api.meta.getFilters(entityName, path)
        setOpened((all) => ({ ...all, [token]: { ...all[token], [path]: fields } }))
    }, [entityName, token])

    const wanted = keys.join("\n")
    const missing = useMemo(() => closedReferences(fieldsMeta, wanted.split("\n")).join("\n"), [fieldsMeta, wanted])
    useEffect(() => {
        if (!missing) return
        let cancelled = false
        Promise.all(missing.split("\n").map(openReference)).catch((err) => {
            if (!cancelled) setOpenError({ token, message: err instanceof Error ? err.message : "Failed to load filter metadata" })
        })
        return () => { cancelled = true }
    }, [missing, openReference, token])

    const failure = openError?.token === token ? openError.message : null
    return {
        fieldsMeta,
        loading: !current || loading || (missing !== "" && !failure),
        error: current ? error ?? (missing ? failure : null) : null,
        openReference,
    }
}

/**
 * Helper hook to dynamically format enum values using backend metadata.
 */
export function useEnumFormatter(entityName: string) {
    const { fieldsMeta } = useEntityFiltersMeta(entityName)

    return function formatEnum(fieldKey: string, value: string): string {
        if (!value) return value
        const fieldMeta = fieldsMeta.find(f => f.key === fieldKey)
        if (!fieldMeta || !fieldMeta.enumValues) return value
        const enumObj = fieldMeta.enumValues.find(e => e.value === value)
        return enumObj ? enumObj.label : value
    }
}
