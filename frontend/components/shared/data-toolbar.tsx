"use client"

import { useCompactMode } from "@/hooks/useCompactMode"

import Link from "next/link"
import { Plus, Search, MoreHorizontal, Columns3, Copy, FileSpreadsheet, Loader2, type LucideIcon } from "lucide-react"
import { cn } from "@/lib/utils"
import { formatCombo } from "@/lib/keyboard-utils"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"

export interface DataToolbarMenuItem {
  label: string
  /** Stands where a toggle has its checkbox. */
  icon?: LucideIcon
  /** When defined, renders as a checkbox toggle item. */
  checked?: boolean
  onClick?: () => void
}

interface DataToolbarProps {
  /** What the list is of: the page's heading. Seen only on a phone, whose tab is too narrow for it. */
  title: string
  onCreateHref?: string
  /** «Создать» that opens a dialog instead of a page. */
  onCreate?: () => void
  onCopyClick?: (() => void) | null
  showSearch?: boolean
  /** Current search text (controlled). */
  searchValue?: string
  /** Called on every keystroke in the search input. */
  onSearchChange?: (value: string) => void
  /** Ref callback for the search <input> — allows parent to focus it (e.g. Ctrl+F). */
  searchInputRef?: React.RefCallback<HTMLInputElement>
  /** The choice of a view, the last of the buttons: its width changes with the name and moves none of them. */
  viewMenu?: React.ReactNode
  /** So many buttons that in a narrow window the search takes a line of its own, with rows ticked or not. */
  crowded?: boolean
  extraButtons?: React.ReactNode
  /** Commands of the ticked rows: shown in place of the buttons before the search. */
  selectionBar?: React.ReactNode
  /** While cards are ticked on a phone: what takes the place of the title, and of every button. */
  picking?: { heading: React.ReactNode; commands: React.ReactNode }
  /** Given an element, the filter panel puts its button there. */
  filterSlotRef?: React.RefCallback<HTMLElement>
  /** Custom items rendered at the top of the "More" dropdown. */
  menuItems?: DataToolbarMenuItem[]
  /** Called when user clicks "Настройка списка" in the More menu. */
  onColumnChooserClick?: () => void
  /** Called when user clicks "Экспорт в Excel". */
  onExportClick?: () => void
  /** False when the list has no export at all. */
  showExport?: boolean
  /** True while export is in progress. */
  exporting?: boolean
}

export function DataToolbar({
  title,
  onCreateHref,
  onCreate,
  onCopyClick,
  showSearch = true,
  searchValue,
  onSearchChange,
  searchInputRef,
  viewMenu,
  crowded = false,
  extraButtons,
  selectionBar,
  picking,
  filterSlotRef,
  menuItems,
  onColumnChooserClick,
  onExportClick,
  showExport = true,
  exporting,
}: DataToolbarProps) {
  const compact = useCompactMode()
  return (
    // The row is laid out by the toolbar's width, not by what is in it: ticking rows never moves the list.
    <div data-material="workspace" className="border-b px-4 [container-type:inline-size]">
      <div className={cn("flex flex-col gap-y-1", compact ? "py-1" : "py-2")}>
      {/* In the title's size, so the list under it stays where it is. */}
      {picking && <div className={compact ? "text-xs" : "text-sm"}>{picking.heading}</div>}
      <h1 className={cn(picking ? "sr-only" : "md:sr-only", "break-words font-semibold leading-4 text-foreground", compact ? "text-xs" : "text-sm")}>{title}</h1>
      {/* On a phone the search has a line of its own and the side buttons are icons, with rows ticked or not. */}
      <div className={cn("flex items-center justify-between gap-y-1.5 max-md:flex-wrap md:gap-x-2", crowded && "[@container(max-width:679px)]:flex-wrap")}>
      <div className={cn("flex items-center gap-2 max-md:min-h-8 max-md:gap-1.5", showSearch ? "max-md:basis-full" : "max-md:min-w-0 max-md:flex-1", // The line keeps the height of its tallest buttons when the commands take their place.
        crowded && "md:[@container(max-width:679px)]:min-h-9", selectionBar ? "min-w-44 flex-1 [container-type:inline-size]" : "max-md:flex-wrap")}>
        {picking?.commands ?? selectionBar ?? <>
        {onCreateHref && (
          <Button size="sm" asChild>
            <Link href={onCreateHref}>
              <Plus className="mr-1.5 h-3.5 w-3.5" />
              Создать
            </Link>
          </Button>
        )}
        {onCreate && (
          <Button size="sm" onClick={onCreate}>
            <Plus className="mr-1.5 h-3.5 w-3.5" />
            Создать
          </Button>
        )}
        {onCopyClick !== undefined && (
          <TooltipProvider delayDuration={300}>
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant="outline"
                  size="icon"
                  className="h-8 w-8"
                  disabled={!onCopyClick}
                  onClick={onCopyClick ?? undefined}
                >
                  <Copy className="h-3.5 w-3.5" />
                </Button>
              </TooltipTrigger>
              <TooltipContent>Создать копию (F9)</TooltipContent>
            </Tooltip>
          </TooltipProvider>
        )}
        {filterSlotRef && <span ref={filterSlotRef} className="contents" />}
        {extraButtons}
        {viewMenu}
        </>}
      </div>

      {/* The search and, last on the right, «Еще»: together on one line, whichever line it is. */}
      <div className={cn("flex items-center gap-2", showSearch
        // Gives way to the buttons, whose width changes with the chosen view.
        ? cn("shrink basis-80 md:min-w-[12.25rem] max-md:basis-full", crowded && "[@container(max-width:679px)]:basis-full")
        : "shrink-0")}>
        {showSearch && (
          <div className="relative min-w-0 flex-1">
            <Search className="absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              ref={searchInputRef}
              placeholder={`Поиск (${formatCombo("mod+f")})`}
              className="h-8 pl-8 text-sm"
              value={searchValue ?? ""}
              onChange={(e) => onSearchChange?.(e.target.value)}
            />
          </div>
        )}
        {!picking && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="outline" size="sm" className="shrink-0">
                <span className="max-md:sr-only">Еще</span>
                <MoreHorizontal className="h-3.5 w-3.5 md:ml-1.5" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              {menuItems?.map((item, i) =>
                item.checked !== undefined ? (
                  <DropdownMenuItem
                    key={i}
                    onSelect={(e) => {
                      e.preventDefault()
                      item.onClick?.()
                    }}
                  >
                    <Checkbox
                      checked={item.checked}
                      className="mr-1.5 pointer-events-none"
                      tabIndex={-1}
                    />
                    {item.label}
                  </DropdownMenuItem>
                ) : (
                  <DropdownMenuItem key={i} onClick={item.onClick}>
                    {item.icon && <item.icon className="mr-2 h-3.5 w-3.5 shrink-0" />}
                    {item.label}
                  </DropdownMenuItem>
                )
              )}
              {menuItems && menuItems.length > 0 && <DropdownMenuSeparator />}
              {showExport && <DropdownMenuItem onClick={onExportClick} disabled={exporting || !onExportClick}>
                {exporting ? (
                  <><Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />Экспорт...</>
                ) : (
                  <><FileSpreadsheet className="mr-2 h-3.5 w-3.5" />Экспорт в Excel</>
                )}
              </DropdownMenuItem>}
              <DropdownMenuItem onClick={onColumnChooserClick}><Columns3 className="mr-2 h-3.5 w-3.5" />Настройка списка</DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </div>
      </div>
      </div>
    </div>
  )
}
