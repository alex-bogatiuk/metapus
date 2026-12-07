"use client"

/**
 * Catch-all related documents page — renders RelatedDocumentsPage
 * for any document entity without a dedicated related-documents route.
 *
 * Route: /documents/[routePrefix]/[id]/related
 *
 * Uses generic apiFetch to call GET /document/{routePrefix}/{id}/related-documents.
 * Document config (apiBasePath, routePrefix, entityTypeLabel) is derived from metadata.
 */

import { useCallback } from "react"
import { useParams } from "next/navigation"
import { RelatedDocumentsPage } from "@/components/shared/related-documents-page"
import { apiFetch } from "@/lib/api"
import { hasDocumentCapability } from "@/lib/document-capabilities"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { useMetadataStore } from "@/stores/useMetadataStore"
import type { RelatedDocumentsResponse } from "@/types/common"

export default function DocumentCatchAllRelatedRoute() {
    const params = useParams<{ routePrefix: string; id: string }>()
    const { routePrefix, id } = params

    const entity = useMetadataStore(s => s.byRoute[routePrefix])
    const loading = useMetadataStore(s => s.loading)
    const canonicalPrefix = entity?.routePrefix
    const basePath = `/document/${canonicalPrefix}`
    const fetchRelated = useCallback((docId: string) =>
        apiFetch<RelatedDocumentsResponse>(`${basePath}/${docId}/related-documents`), [basePath])

    if (loading) return <p role="status" className="p-6 text-sm text-muted-foreground">Загрузка метаданных документа…</p>
    if (!canonicalPrefix || entity?.type !== "document" || !hasDocumentCapability(entity.capabilities, "relatedDocuments")) {
        return <p className="p-6 text-sm text-muted-foreground">Связанные документы недоступны.</p>
    }

    return (
        <RelatedDocumentsPage
            documentId={id}
            backHref={buildEntityUrlByRoute(canonicalPrefix, "document", id)}
            entityTypeLabel={entity.presentation.singular}
            fetcher={fetchRelated}
            sourceEntityKey={entity.key}
            documentConfig={{
                apiBasePath: basePath,
                routePrefix: canonicalPrefix,
                entityTypeLabel: entity.presentation.singular,
                capabilities: entity.capabilities,
            }}
        />
    )
}
