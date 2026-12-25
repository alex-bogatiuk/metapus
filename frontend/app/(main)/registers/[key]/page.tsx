"use client"

/** The records of a register: /registers/[key], for every register of the metadata. */

import { Suspense, use } from "react"
import { notFound } from "next/navigation"
import useSWR from "swr"
import { RegisterRecordsPage } from "@/components/registers/register-records-page"
import { DataTableSkeleton } from "@/components/shared/data-table-skeleton"
import { LoadError, MetadataLoadError } from "@/components/shared/load-error"
import { usePermissions } from "@/hooks/use-permissions"
import { api } from "@/lib/api"
import { allowed, entityReadPermission } from "@/lib/navigation-access"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useFieldMetadataRevision } from "@/stores/useOptionsStore"

export default function RegisterPage({ params }: { params: Promise<{ key: string }> }) {
    const { key } = use(params)
    const entity = useMetadataStore((state) => state.byKey[key])
    const loaded = useMetadataStore((state) => state.loaded)
    const failed = useMetadataStore((state) => state.loadFailed)
    const revision = useFieldMetadataRevision()
    const permissions = usePermissions()
    const known = entity?.type === "register"
    const { data, error, mutate } = useSWR(known ? ["register-metadata", key, revision] : null, () => api.meta.getEntity(key))

    if (failed) return <MetadataLoadError />
    if (loaded && !known) notFound()
    if (known && !permissions.loading && !allowed(entityReadPermission(entity), permissions.has)) {
        return <p role="alert" className="p-6">Нет права на чтение регистра «{entity.presentation.plural}».</p>
    }
    if (error) {
        return <div className="p-4"><LoadError message="Не удалось загрузить описание регистра." retry={async () => { await mutate() }} /></div>
    }
    if (!data || permissions.loading) return <DataTableSkeleton />
    return (
        <Suspense fallback={<DataTableSkeleton />}>
            <RegisterRecordsPage key={key} register={data} editable={!!data.editable && permissions.has(`register:${key}:update`)} />
        </Suspense>
    )
}
