"use client"

import { useEffect, useState } from "react"
import { apiFetch } from "@/lib/api"
import { invalidateResolveCache } from "@/lib/ref-resolver"
import { getSessionGeneration } from "@/lib/auth-scope"
import { withReferenceListParams } from "@/lib/reference-utils"
import type { JsonObject } from "@/lib/json-value"
import type { MetadataField } from "@/lib/schemas/metadata"
import type { CursorListResponse } from "@/types/common"
import { useCurrencyScale } from "@/hooks/useCurrencyScale"

/** The currency a form's money is shown and entered in. */
export interface DocumentCurrency {
    /** Places of the currency's minor unit (2 for RUB, 0 for JPY). */
    scale: number
    /** ISO code shown beside amounts, e.g. "RUB". */
    code: string
}

/** The system's base currency, read once per session (cat_currencies.is_base is unique). */
let baseCurrency: { generation: number; id: string | null } | null = null
let baseRequest: Promise<string | null> | null = null

export function loadBaseCurrency(): Promise<string | null> {
    const generation = getSessionGeneration()
    if (baseCurrency?.generation === generation) return Promise.resolve(baseCurrency.id)
    if (!baseRequest) {
        baseRequest = apiFetch<CursorListResponse<{ id: string }>>(withReferenceListParams("/catalog/currencies", {
            limit: 1, filter: [{ field: "is_base", operator: "eq", value: true }],
        }))
            .then((result) => result.items?.[0]?.id ?? null)
            .catch(() => null)
            .then((id) => {
                baseCurrency = { generation, id }
                baseRequest = null
                return id
            })
    }
    return baseRequest
}

function useBaseCurrencyId(enabled: boolean) {
    const cached = baseCurrency?.generation === getSessionGeneration() ? baseCurrency.id : undefined
    const [loaded, setLoaded] = useState<string | null | undefined>(cached)
    useEffect(() => {
        if (!enabled || loaded !== undefined) return
        let cancelled = false
        void loadBaseCurrency().then((id) => { if (!cancelled) setLoaded(id) })
        return () => { cancelled = true }
    }, [enabled, loaded])
    return {
        id: enabled ? loaded ?? undefined : undefined,
        loading: enabled && loaded === undefined,
        retry: () => {
            baseCurrency = null
            setLoaded(undefined)
        },
    }
}

/** The field that names a document's currency: currencyId, or the first currency reference. */
export function documentCurrencyField(fields: readonly MetadataField[] | undefined): MetadataField | undefined {
    const isCurrency = (field: MetadataField) => field.type === "reference" && field.referenceType === "currency"
    return fields?.find((field) => field.name === "currencyId" && isCurrency(field)) ?? fields?.find(isCurrency)
}

/**
 * Returns the currency field (currencyId or the first currency reference),
 * its resolved unit, loading status and retry action. An empty field uses
 * the base currency. A null currency means the unit is still unknown.
 */
export function useDocumentCurrency(fields: readonly MetadataField[] | undefined, values: JsonObject) {
    const field = documentCurrencyField(fields)
    const own = field ? values[field.name] : undefined
    const ownId = typeof own === "string" && own ? own : undefined
    const base = useBaseCurrencyId(!ownId)
    const id = ownId ?? base.id
    const unit = useCurrencyScale(id)
    return {
        field,
        currency: unit.decimalPlaces === null ? null : { scale: unit.decimalPlaces, code: unit.symbol },
        loading: base.loading || unit.loading,
        retry: () => {
            if (!id) return base.retry()
            invalidateResolveCache("Currency", id)
            unit.retry()
        },
    }
}
