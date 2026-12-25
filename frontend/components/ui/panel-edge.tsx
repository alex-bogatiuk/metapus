"use client"

import * as React from "react"
import { ChevronLeft, ChevronRight } from "lucide-react"
import { buttonVariants } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { formatCombo } from "@/lib/keyboard-utils"
import { cn } from "@/lib/utils"

// How long the pointer has to stay on the edge before the edge wakes up.
// Crossing it on the way to the panel takes a few dozen milliseconds, so
// passing through never shows anything.
const INTENT_DELAY_MS = 350

interface PanelEdgeProps extends Omit<React.ComponentProps<"div">, "onToggle"> {
    /** The panel is unfolded */
    open: boolean
    /** Where the panel stands from the content */
    side: "left" | "right"
    label: string
    /** The combination that does the same, such as "mod+b", for the hint */
    shortcut?: string
    onToggle: () => void
    buttonClassName?: string
}

/**
 * The edge between a side panel and the content. It stays inert while the
 * pointer only passes through it; after the pointer rests on it for
 * INTENT_DELAY_MS it draws the edge, shows a small outline button near the top
 * and folds or unfolds the panel on click. From the keyboard the button is
 * reachable with Tab and shows on focus. The caller places the edge.
 */
export function PanelEdge({
    open, side, label, shortcut, onToggle, buttonClassName, className,
    "aria-keyshortcuts": keyShortcuts, onPointerEnter, onPointerLeave, ...props
}: PanelEdgeProps) {
    const [active, setActive] = React.useState(false)
    const timer = React.useRef<ReturnType<typeof setTimeout> | null>(null)

    const cancel = React.useCallback(() => {
        if (timer.current !== null) clearTimeout(timer.current)
        timer.current = null
    }, [])

    // The edge moves away from the pointer when the panel changes width.
    React.useEffect(() => {
        cancel()
        setActive(false)
    }, [open, cancel])
    React.useEffect(() => cancel, [cancel])

    const Icon = open === (side === "left") ? ChevronLeft : ChevronRight

    return (
        <div
            data-active={active || undefined}
            onPointerEnter={(event) => {
                onPointerEnter?.(event)
                if (event.pointerType !== "mouse") return
                cancel()
                timer.current = setTimeout(() => setActive(true), INTENT_DELAY_MS)
            }}
            onPointerLeave={(event) => {
                onPointerLeave?.(event)
                cancel()
                setActive(false)
            }}
            // Only an awake edge toggles: a stray click on the border while
            // reaching for the panel must not fold it.
            onClick={() => active && onToggle()}
            className={cn(
                "group/edge absolute inset-y-0 z-20 w-4 -translate-x-1/2",
                "after:absolute after:inset-y-0 after:left-1/2 after:w-px after:-translate-x-1/2 after:transition-colors after:duration-150 motion-reduce:after:transition-none",
                "data-[active]:after:bg-ring/50 has-[:focus-visible]:after:bg-ring/50",
                className
            )}
            {...props}
        >
            <Tooltip delayDuration={500}>
                <TooltipTrigger asChild>
                    <button
                        type="button"
                        aria-label={label}
                        aria-keyshortcuts={keyShortcuts}
                        onClick={(event) => {
                            event.stopPropagation()
                            onToggle()
                        }}
                        className={cn(
                            buttonVariants({ variant: "outline", size: "icon" }),
                            // z-10: above the edge's ::after line, which would otherwise show through it.
                            "absolute left-1/2 top-5 z-10 size-6 -translate-x-1/2 rounded-full text-muted-foreground [&_svg]:size-3.5",
                            // Hidden with opacity, not visibility, so Tab still reaches it;
                            // it shows at once, without a fade.
                            "pointer-events-none opacity-0 motion-reduce:transition-none",
                            "group-data-[active]/edge:pointer-events-auto group-data-[active]/edge:opacity-100",
                            "focus-visible:pointer-events-auto focus-visible:opacity-100",
                            buttonClassName
                        )}
                    >
                        <Icon />
                    </button>
                </TooltipTrigger>
                <TooltipContent side={side === "left" ? "right" : "left"} sideOffset={6}>
                    {label}{shortcut && <span className="ml-1 text-muted-foreground"> {formatCombo(shortcut)}</span>}
                </TooltipContent>
            </Tooltip>
        </div>
    )
}
