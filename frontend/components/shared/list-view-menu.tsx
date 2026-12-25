"use client"

import { ChevronDown, Star } from "lucide-react"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { hasConditions, sameConditions, type FilterValues } from "@/lib/filter-utils"
import type { ListView } from "@/types/list-view"
import { cn } from "@/lib/utils"

const ALL = "all"
const ROW = "text-sm max-md:min-h-11"

interface ListViewMenuProps {
  views: ListView[]
  /** The view the list is in (currentView). */
  view: ListView | undefined
  /** The conditions the list has now. */
  filters: FilterValues
  /** null: every record, without conditions. */
  onSelect: (id: string | null) => void
}

/**
 * The view the list is in: the one chosen in this tab, else the one with the
 * list's conditions, which outlive the tab when the choice does not.
 */
export function currentView(views: ListView[], activeViewId: string | null, filters: FilterValues): ListView | undefined {
  return views.find(({ id }) => id === activeViewId)
    ?? views.find(({ config }) => hasConditions(config.filters) && sameConditions(config.filters, filters))
}

/** The button after «Создать» that names the chosen view of the list and changes it. */
export function ListViewMenu({ views, view, filters, onSelect }: ListViewMenuProps) {
  if (views.length === 0) return null
  const changed = !!view && !sameConditions(view.config.filters, filters)
  const all = !view && !hasConditions(filters)
  const name = view?.name ?? (all ? "Все" : "Свой отбор")

  const row = ({ id, name: label, visibility, isDefault }: ListView) => (
    <DropdownMenuRadioItem key={id} value={id} className={ROW}>
      <span className="min-w-0 break-words">
        {label}
        {isDefault && <><Star aria-hidden className="ml-1.5 inline h-3 w-3 fill-primary text-primary" /><span className="sr-only"> (по умолчанию)</span></>}
        {visibility === "shared" && <span className="text-muted-foreground"> (общий)</span>}
        {changed && id === view.id && <span className="text-muted-foreground"> (изменён)</span>}
      </span>
    </DropdownMenuRadioItem>
  )
  const ready = views.filter(({ visibility }) => visibility === "system")
  const saved = views.filter(({ visibility }) => visibility !== "system")

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="outline"
          size="sm"
          className={cn("max-w-36 [@container(min-width:1140px)]:max-w-60 max-md:max-w-fit max-md:min-w-0 max-md:grow max-md:basis-16 max-md:px-2", !all && "bg-accent text-accent-foreground")}
          aria-label={`Вид списка: ${name}${changed ? ", изменён" : ""}`}
          title={name}
        >
          <span className="truncate">{name}</span>
          {changed && <span aria-hidden>*</span>}
          <ChevronDown className="ml-1.5 h-3.5 w-3.5 shrink-0 max-md:ml-1" aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-w-80">
        <DropdownMenuRadioGroup
          value={view?.id ?? (all ? ALL : "")}
          onValueChange={(value) => onSelect(value === ALL ? null : value)}
        >
          <DropdownMenuRadioItem value={ALL} className={ROW}>Все</DropdownMenuRadioItem>
          {ready.map(row)}
          {saved.length > 0 && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuLabel className="text-xs text-muted-foreground">Мои виды</DropdownMenuLabel>
              {saved.map(row)}
            </>
          )}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
