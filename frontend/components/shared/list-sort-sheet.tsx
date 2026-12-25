"use client"

import { ArrowDown, ArrowUp } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { cn } from "@/lib/utils"

interface ListSortSheetProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** The columns the list can be ordered by. */
  columns: readonly { key: string; label: string }[]
  sortColumn: string | null
  sortDirection: "asc" | "desc"
  onSort: (key: string) => void
}

/** The order of a list on a phone, where cards have no column headers to press. It works as they do: a second press turns the order. */
export function ListSortSheet({ open, onOpenChange, columns, sortColumn, sortDirection, onSort }: ListSortSheetProps) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="bottom" className="flex max-h-[80dvh] flex-col gap-0 p-0">
        <SheetHeader className="border-b px-4 py-3 pr-12 text-left">
          <SheetTitle className="text-base">Сортировка</SheetTitle>
          <SheetDescription className="text-xs">Нажмите ещё раз, чтобы изменить порядок.</SheetDescription>
        </SheetHeader>
        <ul className="min-h-0 flex-1 overflow-y-auto py-1">
          {columns.map(({ key, label }) => {
            const current = key === sortColumn
            const Icon = sortDirection === "asc" ? ArrowUp : ArrowDown
            return (
              <li key={key}>
                <button
                  type="button"
                  aria-pressed={current}
                  onClick={() => onSort(key)}
                  className={cn(
                    "flex min-h-11 w-full items-center justify-between gap-3 px-4 text-left text-sm active:bg-accent/65",
                    "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring",
                    current && "font-medium",
                  )}
                >
                  <span className="min-w-0 break-words">{label}</span>
                  {current && (
                    <span className="flex shrink-0 items-center gap-1 text-xs font-normal text-primary">
                      <Icon className="h-3.5 w-3.5" aria-hidden />
                      {sortDirection === "asc" ? "по возрастанию" : "по убыванию"}
                    </span>
                  )}
                </button>
              </li>
            )
          })}
        </ul>
        <div className="border-t p-3">
          <Button className="w-full" onClick={() => onOpenChange(false)}>Готово</Button>
        </div>
      </SheetContent>
    </Sheet>
  )
}
