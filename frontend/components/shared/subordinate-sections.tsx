"use client"

import Link from "next/link"
import { useState } from "react"
import useSWR from "swr"
import { useShallow } from "zustand/react/shallow"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { usePermissions } from "@/hooks/use-permissions"
import { api, apiFetch, buildListQS } from "@/lib/api"
import { getSessionGeneration } from "@/lib/auth-scope"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { entityOptionState, optionAllowsEntry } from "@/lib/option-access"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useOptionAccess } from "@/stores/useOptionsStore"
import type { CursorListParams, CursorListResponse } from "@/types/common"
import type { EntityMeta } from "@/types/metadata"

interface SubordinateSectionsProps {
    ownerKey: string
    ownerLabel: string
    ownerId?: string
}

/** Place in a catalog card's scrollable content to show its subordinate lists. */
export function SubordinateSections({ ownerKey, ownerLabel, ownerId }: SubordinateSectionsProps) {
    const metadata = useMetadataStore(useShallow(({ byKey, byRoute, loaded }) => ({ byKey, byRoute, loaded })))
    const options = useOptionAccess()
    const { has } = usePermissions()
    const children = Object.values(metadata.byKey).filter((child) =>
        child.owner === ownerKey &&
        has(child.readPermission ?? `catalog:${child.key}:read`) &&
        optionAllowsEntry(entityOptionState(child.key, metadata, options)),
    )

    if (children.length === 0) return null
    if (!ownerId) return <p className="mt-6 text-sm text-muted-foreground">Сначала запишите «{ownerLabel}»</p>

    return (
        <div className="mt-6 flex max-w-3xl flex-col gap-6">
            {children.map((child) => (
                <SubordinateSection key={`${child.key}:${ownerId}`} child={child} ownerId={ownerId}
                    canCreate={has(`catalog:${child.key}:create`)} />
            ))}
        </div>
    )
}

function SubordinateSection({ child, ownerId, canCreate }: { child: EntityMeta; ownerId: string; canCreate: boolean }) {
    const generation = getSessionGeneration()
    const { data: fields, error } = useSWR([generation, "subordinate-filters", child.name], () => api.meta.getFilters(child.name))
    if (error || !fields?.some((field) => field.key === "ownerId")) return null
    return <SubordinateList child={child} ownerId={ownerId} canCreate={canCreate} />
}

interface SubordinateRow {
    id: string
    code: string
    name: string
}

function SubordinateList({ child, ownerId, canCreate }: { child: EntityMeta; ownerId: string; canCreate: boolean }) {
    const route = child.routePrefix ?? child.key
    const listPath = buildEntityUrlByRoute(route, "catalog")
    const generation = getSessionGeneration()
    const [page, setPage] = useState<Pick<CursorListParams, "before" | "after">>({})
    const path = `/catalog/${route}${buildListQS({
        ...page, limit: 20, skipCount: true, filter: [{ field: "ownerId", operator: "eq", value: ownerId }],
    })}`
    const { data, error } = useSWR([generation, path], () => apiFetch<CursorListResponse<SubordinateRow>>(path))
    const title = child.presentation.plural
    return (
        <section aria-label={title} className="flex flex-col gap-2">
            <header className="flex items-center justify-between gap-2">
                <h2 className="text-sm font-semibold">{title}</h2>
                {canCreate && <Button asChild size="sm" variant="outline">
                    <Link href={`${listPath}/new?${new URLSearchParams({ ownerId })}`}>Создать</Link>
                </Button>}
            </header>
            {error ? <p role="alert" className="text-sm text-destructive">Не удалось загрузить список.</p>
                : !data ? <p role="status" className="text-sm text-muted-foreground">Загрузка…</p>
                : data.items.length === 0 ? <p className="text-sm text-muted-foreground">Нет элементов</p>
                : <Table>
                    <TableHeader><TableRow><TableHead>Код</TableHead><TableHead>Наименование</TableHead></TableRow></TableHeader>
                    <TableBody>{data.items.map((row) => (
                        <TableRow key={row.id}>
                            <TableCell>{row.code}</TableCell>
                            <TableCell><Link className="hover:underline" href={`${listPath}/${row.id}`}>{row.name}</Link></TableCell>
                        </TableRow>
                    ))}</TableBody>
                </Table>}
            {(data?.hasPrev || data?.hasMore) && <div className="flex gap-2">
                <Button size="sm" variant="outline" disabled={!data.prevCursor} onClick={() => setPage({ before: data.prevCursor })}>Назад</Button>
                <Button size="sm" variant="outline" disabled={!data.nextCursor} onClick={() => setPage({ after: data.nextCursor })}>Далее</Button>
            </div>}
        </section>
    )
}
