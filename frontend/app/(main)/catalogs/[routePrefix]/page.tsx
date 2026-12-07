"use client"

/**
 * Catch-all catalog list page — renders metadata-driven AutoList
 * for catalog entities without a dedicated page component.
 *
 * Route: /catalogs/[routePrefix]
 *
 * Next.js prefers specific routes (e.g. /catalogs/counterparties/page.tsx)
 * over this dynamic segment, so custom pages take priority automatically.
 *
 * If routePrefix is not found in entityRegistry or metadata store,
 * the page returns 404 to prevent arbitrary slugs from rendering.
 */

import { Suspense, use, useEffect } from "react"
import { notFound } from "next/navigation"
import { entityRegistry } from "@/lib/entity-registry"
import { registerFromMetadata } from "@/lib/entity-registry-defaults"
import { MetadataLoadError } from "@/components/shared/load-error"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { DataTableSkeleton } from "@/components/shared/data-table-skeleton"
import AutoList from "@/components/shared/auto-list"

// Auto-discover entities from backend metadata
registerFromMetadata()

interface PageProps {
    params: Promise<{
        routePrefix: string
    }>
}

function LoadingFallback() {
    return <DataTableSkeleton showToolbar={true} />
}

export default function CatalogCatchAllPage({ params }: PageProps) {
    const { routePrefix } = use(params)
    const getEntityByRoute = useMetadataStore((s) => s.getEntityByRoute)
    const metadataLoaded = useMetadataStore((s) => s.loaded)
    const metadataLoading = useMetadataStore((s) => s.loading)
    const metadataFailed = useMetadataStore((s) => s.loadFailed)
    const fetchMetadata = useMetadataStore((s) => s.fetch)

    useEffect(() => {
        if (!metadataLoaded && !metadataLoading && !metadataFailed) {
            fetchMetadata()
        }
    }, [metadataLoaded, metadataLoading, metadataFailed, fetchMetadata])

    if (metadataLoaded) {
        registerFromMetadata()
    }

    // Check UIRegistry for custom list component
    const registration = entityRegistry.getByRoute(routePrefix)

    if (registration?.listComponent) {
        const CustomList = registration.listComponent
        return (
            <Suspense fallback={<LoadingFallback />}>
                <CustomList entityName={registration.entityName} />
            </Suspense>
        )
    }

    const entity = getEntityByRoute(routePrefix)

    if (!registration && !entity) {
        if (metadataFailed) return <MetadataLoadError />
        if (metadataLoaded) notFound()
        return <LoadingFallback />
    }

    const entityName = registration?.entityName ?? entity?.key ?? routePrefix
    // Use canonical singular routePrefix from metadata for API calls,
    // not the pluralized URL segment (e.g. "rate-source" not "rate-sources").
    const canonicalPrefix = entity?.routePrefix ?? registration?.routePrefix ?? routePrefix

    return (
        <Suspense fallback={<LoadingFallback />}>
            <AutoList
                key={canonicalPrefix}
                entityName={entityName}
                entityType="catalog"
                routePrefix={canonicalPrefix}
            />
        </Suspense>
    )
}
