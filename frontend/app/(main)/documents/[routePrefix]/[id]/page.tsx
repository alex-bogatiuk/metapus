"use client"

/**
 * Catch-all document form page — renders metadata-driven AutoForm
 * for document entities without a dedicated form component.
 *
 * Route: /documents/[routePrefix]/[id]
 *
 * [id] can be a UUID (edit existing) or "new" (create).
 *
 * If routePrefix is not found in entityRegistry or metadata store,
 * the page returns 404 to prevent arbitrary slugs from rendering.
 */

import { Suspense, use, useEffect } from "react"
import { notFound } from "next/navigation"
import { entityRegistry } from "@/lib/entity-registry"
import { registerFromMetadata } from "@/lib/entity-registry-defaults"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { MetadataLoadError } from "@/components/shared/load-error"
import { OptionCreateGate } from "@/components/shared/option-create-gate"
import AutoForm from "@/components/shared/auto-form"

// Auto-discover entities from backend metadata
registerFromMetadata()

interface PageProps {
    params: Promise<{
        routePrefix: string
        id: string
    }>
}

function LoadingFallback() {
    return <div className="h-full bg-workspace-surface" aria-hidden="true" />
}

export default function DocumentCatchAllFormPage({ params }: PageProps) {
    const { routePrefix, id } = use(params)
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

    const registration = entityRegistry.getByRoute(routePrefix)
    const entity = getEntityByRoute(routePrefix)

    if (!registration && !entity) {
        if (metadataFailed) return <MetadataLoadError />
        if (metadataLoaded) notFound()
        if (id !== "new") return <LoadingFallback />
    }

    const CustomForm = registration?.formComponent
    const DetailContent = registration?.detailContent
    const existingId = id === "new" ? undefined : id
    const form = CustomForm ? (
        <CustomForm id={existingId} entityName={registration.entityName} />
    ) : (
        <AutoForm
            entityName={registration?.entityName ?? entity?.key ?? routePrefix}
            entityType="document"
            routePrefix={entity?.routePrefix ?? registration?.routePrefix ?? routePrefix}
            id={existingId}
            appendContent={DetailContent && existingId ? <DetailContent id={existingId} /> : undefined}
            renderField={registration?.renderField}
        />
    )

    return (
        <Suspense fallback={<LoadingFallback />}>
            {existingId ? form : <OptionCreateGate entity={routePrefix}>{form}</OptionCreateGate>}
        </Suspense>
    )
}
