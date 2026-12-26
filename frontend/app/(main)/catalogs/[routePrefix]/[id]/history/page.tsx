"use client"

/** Route: /catalogs/[routePrefix]/[id]/history, the history of a catalog. */

import { use } from "react"
import { ObjectHistoryPage } from "@/components/shared/object-history-page"

export default function CatalogHistoryRoute({ params }: { params: Promise<{ routePrefix: string; id: string }> }) {
    const { routePrefix, id } = use(params)
    return <ObjectHistoryPage type="catalog" routePrefix={routePrefix} id={id} />
}
