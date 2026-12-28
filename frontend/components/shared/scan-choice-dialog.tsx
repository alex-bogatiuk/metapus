"use client"

import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import type { ScannedItem } from "@/lib/item-scan"
import { formatSummaryNumber } from "@/lib/selection-summary"

interface ScanChoiceDialogProps {
    code: string
    items: readonly ScannedItem[]
    /** Null when the user closed it without a choice. */
    onChoose: (item: ScannedItem | null) => void
}

/** Asks which item a scanned code means: ↑/↓ and Enter, or a click. */
export function ScanChoiceDialog({ code, items, onChoose }: ScanChoiceDialogProps) {
    const onKeyDown = (event: React.KeyboardEvent<HTMLUListElement>) => {
        if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return
        event.preventDefault()
        const buttons = [...event.currentTarget.querySelectorAll("button")]
        const at = buttons.findIndex((button) => button === document.activeElement)
        buttons[Math.max(0, Math.min(buttons.length - 1, at + (event.key === "ArrowDown" ? 1 : -1)))]?.focus()
    }
    return (
        <Dialog open onOpenChange={(open) => { if (!open) onChoose(null) }}>
            <DialogContent className="max-w-lg gap-3">
                <DialogHeader>
                    <DialogTitle>Какой товар отсканирован?</DialogTitle>
                    <DialogDescription>Код «{code}» указан у нескольких товаров или упаковок.</DialogDescription>
                </DialogHeader>
                <ul className="max-h-[50vh] space-y-1 overflow-auto p-0.5" onKeyDown={onKeyDown}>
                    {items.map((item, index) => (
                        <li key={`${item.id}-${index}`}>
                            <button type="button" autoFocus={index === 0} onClick={() => onChoose(item)}
                                className="flex w-full items-baseline gap-3 rounded-md border px-3 py-2 text-left text-sm outline-none hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring">
                                <span className="min-w-0 flex-1">
                                    <span className="block break-words font-medium">{item.name}</span>
                                    <span className="block text-xs text-muted-foreground">{[item.code, item.note].filter(Boolean).join(" · ")}</span>
                                </span>
                                <span className="shrink-0 tabular-nums">+{formatSummaryNumber(item.quantity)}</span>
                            </button>
                        </li>
                    ))}
                </ul>
            </DialogContent>
        </Dialog>
    )
}
