import { z } from "zod"
import type { JsonValue } from "@/lib/json-value"
import { assertCurrentSession, getSessionGeneration, onScopeReset } from "@/lib/auth-scope"
import { entitySummarySchema, entityMetadataSchema, filterFieldMetadataSchema, type EntityMetadata } from "@/lib/schemas/metadata"
import { preferencesSchema } from "@/lib/schemas/preferences"
import { listViewSchema, createListViewSchema, updateListViewSchema } from "@/lib/schemas/list-views"
import { reportVariantSchema, variantConfigSchema } from "@/lib/schemas/report-variants"
import { settingsSectionSchemas, systemSettingsSchema, type SettingsSection } from "@/lib/schemas/settings"
import { useTenantSettingsStore } from "@/stores/useTenantSettingsStore"
import type { ListView } from "@/types/list-view"
import type { FilterFieldMeta } from "@/types/filter"
import { apiFetch, checkedJSON } from "./core"

export type MetadataEntityResponse = EntityMetadata

// ── Caches ─────────────────────────────────────────────────────────────

const registeredKeys = new Map<string, string>()
const metaEntityCache = new Map<string, Promise<MetadataEntityResponse>>()
const metaEntityValueCache = new Map<string, MetadataEntityResponse>()
const metaFiltersCache = new Map<string, Promise<FilterFieldMeta[]>>()
const metaFiltersValueCache = new Map<string, FilterFieldMeta[]>()
const listViewsCache = new Map<string, Promise<ListView[]>>()
const listViewsValueCache = new Map<string, ListView[]>()

export function clearFieldMetadata() {
    metaEntityCache.clear()
    metaEntityValueCache.clear()
    metaFiltersCache.clear()
    metaFiltersValueCache.clear()
}

onScopeReset(() => {
    registeredKeys.clear()
    clearFieldMetadata()
    listViewsCache.clear(); listViewsValueCache.clear()
})

function normalizeMetadataName(entityName: string): string {
    const normalized = entityName.trim()
    if (!normalized) {
        throw new Error("Metadata entity name is required")
    }
    return registeredKeys.get(normalized) ?? normalized
}

function normalizeListViewEntityType(entityType: string): string {
    const normalized = entityType.trim()
    if (!normalized) {
        throw new Error("List view entity type is required")
    }
    return normalized
}

export function getCachedMetaEntity(entityName: string): Promise<MetadataEntityResponse> {
    const generation = getSessionGeneration()
    const normalized = normalizeMetadataName(entityName)
    const value = metaEntityValueCache.get(normalized)
    if (value) return Promise.resolve(value)

    const cached = metaEntityCache.get(normalized)
    if (cached) return cached

    const request = apiFetch<JsonValue>(
        `/meta/${encodeURIComponent(entityName.trim())}`
    ).then(val => entityMetadataSchema.parse(val)).then((data) => {
        assertCurrentSession(generation)
        if (metaEntityCache.get(normalized) === request) metaEntityValueCache.set(normalized, data)
        return data
    }).catch((err) => {
        assertCurrentSession(generation)
        if (metaEntityCache.get(normalized) === request) metaEntityCache.delete(normalized)
        throw err
    })

    metaEntityCache.set(normalized, request)
    return request
}

function metaFiltersPath(entityName: string, path: string): string {
    const behind = path && `?path=${encodeURIComponent(path)}`
    return `/meta/${encodeURIComponent(normalizeMetadataName(entityName))}/filters${behind}`
}

/** The filter fields of an entity or, with `path`, the ones behind its nested reference. */
export function getCachedMetaFilters(entityName: string, path = ""): Promise<FilterFieldMeta[]> {
    const generation = getSessionGeneration()
    const url = metaFiltersPath(entityName, path)
    const value = metaFiltersValueCache.get(url)
    if (value) return Promise.resolve(value)

    const cached = metaFiltersCache.get(url)
    if (cached) return cached

    const request = apiFetch<JsonValue>(url).then(val => z.array(filterFieldMetadataSchema).parse(val)).then((data) => {
        assertCurrentSession(generation)
        if (metaFiltersCache.get(url) === request) metaFiltersValueCache.set(url, data)
        return data
    }).catch((err) => {
        assertCurrentSession(generation)
        if (metaFiltersCache.get(url) === request) metaFiltersCache.delete(url)
        throw err
    })

    metaFiltersCache.set(url, request)
    return request
}

export function readCachedMetaFilters(entityName: string, path = ""): FilterFieldMeta[] | undefined {
    if (!entityName.trim()) return undefined
    return metaFiltersValueCache.get(metaFiltersPath(entityName, path))
}

export function readCachedMetaEntity(entityName: string): MetadataEntityResponse | undefined {
    if (!entityName.trim()) return undefined
    const normalized = normalizeMetadataName(entityName)
    return metaEntityValueCache.get(normalized)
}

function setCachedListViews(entityType: string, views: ListView[]): void {
    const normalized = normalizeListViewEntityType(entityType)
    listViewsValueCache.set(normalized, views)
    listViewsCache.set(normalized, Promise.resolve(views))
}

function updateCachedListViews(updater: (views: ListView[], entityType: string) => ListView[]): void {
    for (const [entityType, views] of listViewsValueCache.entries()) {
        setCachedListViews(entityType, updater(views, entityType))
    }
}

export function getCachedListViews(entityType: string): Promise<ListView[]> {
    const generation = getSessionGeneration()
    const normalized = normalizeListViewEntityType(entityType)
    const value = listViewsValueCache.get(normalized)
    if (value) return Promise.resolve(value)

    const cached = listViewsCache.get(normalized)
    if (cached) return cached

    const request = checkedJSON(
        `/me/list-views/${encodeURIComponent(normalized)}`, listViewSchema.array()
    ).then((views) => {
        assertCurrentSession(generation)
        listViewsValueCache.set(normalized, views)
        return views
    }).catch((err) => {
        assertCurrentSession(generation)
        listViewsCache.delete(normalized)
        throw err
    })

    listViewsCache.set(normalized, request)
    return request
}

export function readCachedListViews(entityType: string): ListView[] | undefined {
    const normalized = entityType.trim()
    if (!normalized) return undefined
    return listViewsValueCache.get(normalized)
}

// ── Meta APIs ─────────────────────────────────────────────────────────

export const metaApi = {
    listEntities: async () => {
        const generation = getSessionGeneration()
        const entities = z.array(entitySummarySchema).parse(await apiFetch<JsonValue>("/meta/entities"))
        assertCurrentSession(generation)
        registeredKeys.clear()
        for (const entity of entities) registeredKeys.set(entity.name, entity.key)
        return entities
    },
    getFilters: getCachedMetaFilters,
    getEntity: getCachedMetaEntity,
}

export const preferencesApi = {
    get: () =>
        apiFetch("/me/preferences").then(value => preferencesSchema.parse(value)),

    saveInterface: (data: Partial<import("@/types/user-prefs").InterfacePrefs>) =>
        apiFetch<void>("/me/preferences/interface", {
            method: "PUT",
            body: JSON.stringify(data),
        }),

    saveListFilters: (entityType: string, data: import("@/lib/filter-utils").FilterValues) =>
        apiFetch<void>(`/me/preferences/list-filters/${entityType}`, {
            method: "PUT",
            body: JSON.stringify(data),
        }),

    saveListColumns: (entityType: string, data: string[] | Record<string, number>) =>
        apiFetch<void>(`/me/preferences/list-columns/${entityType}`, {
            method: "PUT",
            body: JSON.stringify(data),
        }),

    saveDashboardLayout: (layout: import("@/types/dashboard").DashboardLayout) =>
        apiFetch<void>("/me/preferences/dashboard-layout", {
            method: "PUT",
            body: JSON.stringify(layout),
        }),

    saveFavorites: (items: import("@/types/user-prefs").FavoriteItem[]) =>
        apiFetch<void>("/me/preferences/favorites", {
            method: "PUT",
            body: JSON.stringify(items),
        }),
}

export const listViewsApi = {
    list: getCachedListViews,

    create: async (data: import("@/types/list-view").CreateListViewRequest) => {
        const generation = getSessionGeneration()
        const created = await checkedJSON("/me/list-views", listViewSchema, {
            method: "POST",
            body: JSON.stringify(createListViewSchema.parse(data)),
        })
        assertCurrentSession(generation)
        const cached = readCachedListViews(created.entityType)
        if (cached) setCachedListViews(created.entityType, [...cached, created])
        return created
    },

    update: async (id: string, data: import("@/types/list-view").UpdateListViewRequest) => {
        const generation = getSessionGeneration()
        const updated = await checkedJSON(`/me/list-views/${id}`, listViewSchema, {
            method: "PUT",
            body: JSON.stringify(updateListViewSchema.parse(data)),
        })
        assertCurrentSession(generation)
        updateCachedListViews((views, entityType) => {
            const hasUpdatedView = views.some((view) => view.id === updated.id)
            if (!hasUpdatedView && entityType !== updated.entityType) return views
            return views.map((view) => view.id === updated.id ? updated : view)
        })
        return updated
    },

    delete: async (id: string) => {
        const generation = getSessionGeneration()
        await apiFetch<void>(`/me/list-views/${id}`, { method: "DELETE" })
        assertCurrentSession(generation)
        updateCachedListViews((views) => views.filter((view) => view.id !== id))
    },

    setDefault: async (id: string) => {
        const generation = getSessionGeneration()
        await apiFetch<void>(`/me/list-views/${id}/default`, { method: "PUT" })
        assertCurrentSession(generation)
        // The former default changes too, and both get new versions: they are read anew.
        for (const [entityType, views] of listViewsValueCache.entries()) {
            if (!views.some((view) => view.id === id)) continue
            listViewsValueCache.delete(entityType)
            listViewsCache.delete(entityType)
        }
    },
}

export const reportsApi = {
    variants: {
        list: (datasetKey: string) =>
            apiFetch<import("@/types/report-variant").ReportVariant[]>(`/reports/${datasetKey}/variants`).then(value => reportVariantSchema.array().parse(value)),
        create: (data: import("@/types/report-variant").CreateVariantRequest) =>
            apiFetch<import("@/types/report-variant").ReportVariant>("/reports/variants", {
                method: "POST",
                body: JSON.stringify({ ...data, config: variantConfigSchema.parse(data.config) }),
            }).then(value => reportVariantSchema.parse(value)),
        update: (id: string, data: import("@/types/report-variant").UpdateVariantRequest) =>
            apiFetch<void>(`/reports/variants/${id}`, {
                method: "PUT",
                body: JSON.stringify({ ...data, config: variantConfigSchema.parse(data.config) }),
            }),
        delete: (id: string) =>
            apiFetch<void>(`/reports/variants/${id}`, {
                method: "DELETE",
            }),
    },
}

export const settingsApi = {
    get: () =>
        apiFetch("/settings").then(value => systemSettingsSchema.parse(value)),
    getGeneral: () =>
        apiFetch("/settings/general").then(value => settingsSectionSchemas.general.parse(value)),
    updateSection: <S extends SettingsSection>(section: S, data: import("@/types/settings").SystemSettings[S], version: number) =>
        apiFetch(`/settings/${section}`, {
            method: "PATCH",
            body: JSON.stringify({ data, version }),
        }).then(value => {
            const parsed = systemSettingsSchema.parse(value)
            if (section === "general") {
                useTenantSettingsStore.getState().setTimezone(parsed.general.timezone)
            }
            return parsed
        }),
}
