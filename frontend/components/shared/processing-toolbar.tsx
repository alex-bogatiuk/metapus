"use client"

import { createContext, useContext, type ReactNode } from "react"
import { Info } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Label } from "@/components/ui/label"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { cn } from "@/lib/utils"

/** What the page of a processing tells its toolbar. Absent where the same form stands in a dialog or a card. */
export const ProcessingPageContext = createContext<{ description: string } | null>(null)

interface ProcessingToolbarProps {
    /** What to show or to do, in the order of work: the fields, then the command they are for. */
    children?: ReactNode
    /** The commands about what is already shown: print, refresh. They stand on the right. */
    actions?: ReactNode
}

/**
 * The strip at the top of a processing. It takes the whole width of the page and
 * stays in sight while the content scrolls, as the toolbar of a document does.
 */
export function ProcessingToolbar({ children, actions }: ProcessingToolbarProps) {
    const page = useContext(ProcessingPageContext)
    return (
        <div data-material={page ? "workspace" : undefined}
            className={cn("flex flex-wrap items-end gap-x-3 gap-y-2", page && "-mx-4 border-b px-4 py-2 lg:sticky lg:top-0 lg:z-40")}>
            {children}
            {(actions || page?.description) && (
                <div className="ml-auto flex flex-wrap items-center gap-2">
                    {actions}
                    {page?.description && (
                        <Popover>
                            <PopoverTrigger asChild>
                                <Button type="button" variant="ghost" size="icon" className="h-8 w-8 text-muted-foreground" aria-label="Описание обработки">
                                    <Info className="h-4 w-4" />
                                </Button>
                            </PopoverTrigger>
                            <PopoverContent align="end" className="w-80 text-sm">{page.description}</PopoverContent>
                        </Popover>
                    )}
                </div>
            )}
        </div>
    )
}

/** A field of the toolbar with its name above it. */
export function ToolbarField({ label, htmlFor, className, children }: {
    label: string
    htmlFor?: string
    className?: string
    children: ReactNode
}) {
    return (
        <div className={cn("grid w-48 max-w-full gap-1 max-sm:w-full", className)}>
            <Label htmlFor={htmlFor} className="text-xs font-normal text-muted-foreground">{label}</Label>
            {children}
        </div>
    )
}

/** Fields of a comfortable width side by side: as many as fit, never stretched to the whole page. */
export const PROCESSING_FIELDS = "grid grid-cols-[repeat(auto-fill,minmax(min(100%,18rem),20rem))] gap-4"
