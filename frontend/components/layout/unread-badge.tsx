"use client"

import { cn } from "@/lib/utils"
import { useNotificationStore } from "@/stores/useNotificationStore"

/** What a screen reader says of the unread notifications; empty when there are none. */
export function unreadLabel(count: number): string {
    return count > 0 ? `непрочитанных уведомлений: ${count}` : ""
}

/**
 * The number of unread notifications over the corner of the control that leads
 * to them; nothing when all are read. The control names the number itself
 * (unreadLabel), and the badge lets clicks through to it.
 */
export function UnreadBadge({ className }: { className?: string }) {
    const count = useNotificationStore((s) => s.unreadCount)
    if (count <= 0) return null
    return (
        <span
            // A new number comes in with the badge animation.
            key={count}
            aria-hidden
            data-unread-badge
            className={cn(
                "pointer-events-none absolute flex h-4 min-w-4 items-center justify-center rounded-full bg-destructive px-1 text-[10px] font-semibold leading-none tabular-nums text-destructive-foreground ring-2 animate-badge-in",
                className,
            )}
        >
            {count > 99 ? "99+" : count}
        </span>
    )
}
