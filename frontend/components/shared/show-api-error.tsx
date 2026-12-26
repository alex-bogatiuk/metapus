"use client"

import Link from "next/link"
import { toast } from "sonner"
import { ApiError } from "@/lib/api"
import { linkedMessage } from "@/lib/linked-message"

/**
 * Notifies of a failed request. The documents the server names in the message
 * become links; such a notification stays until it is closed or a link is
 * followed, for the user acts on it.
 */
export function showApiError(err: Error | null, fallback: string) {
    const body = err instanceof ApiError ? err.parsedBody : undefined
    const message = body?.message ?? (err instanceof ApiError ? fallback : err?.message ?? fallback)
    const parts = linkedMessage(message, body?.details?.objects)
    if (!parts.some((part) => part.href)) {
        toast.error(message)
        return
    }
    const id = "linked-error"
    toast.error(
        <span>
            {parts.map((part, index) => part.href
                ? <Link key={index} href={part.href} className="font-medium underline underline-offset-2" onClick={() => toast.dismiss(id)}>{part.text}</Link>
                : <span key={index}>{part.text}</span>)}
        </span>,
        { id, duration: Infinity },
    )
}
