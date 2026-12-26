"use client"

/** Route: /documents/[routePrefix]/[id]/history, the history of a document. */

import { use } from "react"
import { ObjectHistoryPage } from "@/components/shared/object-history-page"

export default function DocumentHistoryRoute({ params }: { params: Promise<{ routePrefix: string; id: string }> }) {
    const { routePrefix, id } = use(params)
    return <ObjectHistoryPage type="document" routePrefix={routePrefix} id={id} />
}
