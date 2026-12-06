"use client"

/**
 * Catch-all document movements page — renders DocumentMovementsPage
 * for any document entity without a dedicated movements route.
 *
 * Route: /documents/[routePrefix]/[id]/movements
 *
 * Uses generic apiFetch to call GET /document/{routePrefix}/{id}/movements
 * and GET /document/{routePrefix}/{id} for the document number.
 */

import { useCallback } from "react"
import { useParams } from "next/navigation"
import { DocumentMovementsPage } from "@/components/shared/document-movements-page"
import { apiFetch } from "@/lib/api"
import { hasDocumentCapability } from "@/lib/document-capabilities"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { useMetadataStore } from "@/stores/useMetadataStore"
import type { DocumentMovementsResponse } from "@/types/common"

export default function DocumentCatchAllMovementsRoute() {
    const params = useParams<{ routePrefix: string; id: string }>()
    const { routePrefix, id } = params

    const entity = useMetadataStore(s => s.byRoute[routePrefix])
    const loading = useMetadataStore(s => s.loading)
    const canonicalPrefix = entity?.routePrefix
    const basePath = `/document/${canonicalPrefix}`
    const fetchMovements = useCallback((docId: string) =>
        apiFetch<DocumentMovementsResponse>(`${basePath}/${docId}/movements`), [basePath])
    const fetchNumber = useCallback((docId: string) =>
        apiFetch<{ number: string }>(`${basePath}/${docId}`), [basePath])

    if (loading) return <p role="status" className="p-6 text-sm text-muted-foreground">Загрузка метаданных документа…</p>
    if (!canonicalPrefix || entity?.type !== "document" || !hasDocumentCapability(entity.capabilities, "movements")) {
        return <p className="p-6 text-sm text-muted-foreground">Движения документа недоступны.</p>
    }

    return (
        <DocumentMovementsPage
            documentId={id}
            backHref={buildEntityUrlByRoute(canonicalPrefix, "document", id)}
            documentLabel={entity.presentation.singular}
            numberFetcher={fetchNumber}
            fetcher={fetchMovements}
        />
    )
}
