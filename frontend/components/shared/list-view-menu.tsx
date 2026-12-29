"use client"

import { useRef, useState } from "react"
import { ChevronDown, ListPlus, MoreHorizontal, Pencil, RefreshCw, Save, Star, StarOff, Trash2, Undo2 } from "lucide-react"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { SaveViewDialog } from "@/components/shared/save-view-dialog"
import type { UseListViewsReturn } from "@/hooks/useListViews"
import { hasConditions, sameConditions, type FilterValues } from "@/lib/filter-utils"
import { canEditSavedView } from "@/lib/saved-view-policy"
import { useAuthStore } from "@/stores/useAuthStore"
import type { ListView } from "@/types/list-view"
import { cn } from "@/lib/utils"

const NONE = "none"
const ROW = "text-sm max-md:min-h-11"
const ICON = "mr-2 h-3.5 w-3.5 shrink-0"

type ViewDialog = { kind: "save" } | { kind: "rename" | "delete"; view: ListView }

interface ListViewMenuProps {
  /** The views saved for the list and what is done with them. */
  saved: UseListViewsReturn
  /** The view the list is in (currentView). */
  view: ListView | undefined
  /** The conditions the list has now. */
  filters: FilterValues
  /** null: no view. */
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

/**
 * Everything about the saved views of a list («отборы»): the button that names
 * the chosen one, whose menu chooses, edits and saves them. It stands there
 * before the first is saved too, so saving always has the same place. Beside it,
 * only while the conditions of the chosen one are changed, what to do with them.
 */
export function ListViewMenu({ saved, view, filters, onSelect }: ListViewMenuProps) {
  const { views } = saved
  const user = useAuthStore((state) => state.user)
  const trigger = useRef<HTMLButtonElement>(null)
  const [dialog, setDialog] = useState<ViewDialog | null>(null)
  // A dialog waits for its menu to be gone: opened over a closing one, it would leave the page locked.
  const next = useRef<ViewDialog | null>(null)
  const changed = !!view && !sameConditions(view.config.filters, filters)
  const label = `Отбор: ${view ? `${view.name}${changed ? ", изменён" : ""}` : "не выбран"}`

  // The hook tells of a failure in a toast.
  const run = (action: Promise<void>) => { action.catch(() => undefined) }
  // «Сохранить изменения» may be gone with the changes: the focus goes to the button that stays.
  const focusViews = (event: Event) => {
    event.preventDefault()
    trigger.current?.focus()
  }
  const menuClosed = (event: Event) => {
    if (!next.current) return focusViews(event)
    event.preventDefault()
    setDialog(next.current)
    next.current = null
  }
  const saveAsNew = (
    <DropdownMenuItem className={ROW} onSelect={() => { next.current = { kind: "save" } }}>
      <ListPlus className={ICON} aria-hidden />{views.length > 0 ? "Сохранить как новый отбор…" : "Сохранить отбор…"}
    </DropdownMenuItem>
  )

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            ref={trigger}
            variant="outline"
            size="sm"
            className={cn("max-w-36 [@container(min-width:680px)]:max-w-44 [@container(min-width:1140px)]:max-w-64 max-md:max-w-fit max-md:min-w-0 max-md:grow max-md:basis-16 max-md:px-2", view && "bg-accent text-accent-foreground")}
            aria-label={label}
            title={label}
          >
            <span className="truncate">{view ? <><span className="max-md:hidden">Отбор: </span>{view.name}</> : "Отбор"}</span>
            <ChevronDown aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-80 max-w-[calc(100vw-1rem)]" onCloseAutoFocus={menuClosed}>
          {views.length > 0 ? (
            <DropdownMenuRadioGroup value={view?.id ?? NONE} onValueChange={(value) => onSelect(value === NONE ? null : value)}>
              <DropdownMenuRadioItem value={NONE} className={ROW}>Без отбора</DropdownMenuRadioItem>
              {views.map((item) => (
                <div key={item.id} className="flex items-center gap-1">
                  <DropdownMenuRadioItem value={item.id} className={cn(ROW, "min-w-0 flex-1")}>
                    <span className="min-w-0 break-words">
                      {item.name}
                      {item.isDefault && <><Star aria-hidden className="ml-1.5 inline h-3 w-3 fill-primary text-primary" /><span className="sr-only"> (по умолчанию)</span></>}
                      {item.visibility !== "personal" && <span className="text-muted-foreground"> (общий)</span>}
                    </span>
                  </DropdownMenuRadioItem>
                  {canEditSavedView(item, user) && (
                    <DropdownMenuSub>
                      {/* «…» in place of the arrow of a submenu. */}
                      <DropdownMenuSubTrigger
                        className="h-8 w-8 shrink-0 justify-center p-0 text-muted-foreground focus:text-foreground max-md:h-11 max-md:w-11 [&>svg:last-child]:hidden"
                        aria-label={`Правка отбора «${item.name}»`}
                      >
                        <MoreHorizontal className="h-4 w-4" aria-hidden />
                      </DropdownMenuSubTrigger>
                      <DropdownMenuSubContent>
                        {item.id === view?.id && (
                          <DropdownMenuItem className={ROW} onSelect={() => run(saved.overwriteView(item.id))}>
                            <RefreshCw className={ICON} aria-hidden />Обновить условия и колонки
                          </DropdownMenuItem>
                        )}
                        <DropdownMenuItem className={ROW} onSelect={() => { next.current = { kind: "rename", view: item } }}>
                          <Pencil className={ICON} aria-hidden />Переименовать…
                        </DropdownMenuItem>
                        <DropdownMenuItem className={ROW} onSelect={() => run(saved.setDefault(item.id, !item.isDefault))}>
                          {item.isDefault
                            ? <><StarOff className={ICON} aria-hidden />Не открывать по умолчанию</>
                            : <><Star className={ICON} aria-hidden />Открывать по умолчанию</>}
                        </DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem className={cn(ROW, "text-destructive focus:text-destructive")} onSelect={() => { next.current = { kind: "delete", view: item } }}>
                          <Trash2 className={ICON} aria-hidden />Удалить…
                        </DropdownMenuItem>
                      </DropdownMenuSubContent>
                    </DropdownMenuSub>
                  )}
                </div>
              ))}
            </DropdownMenuRadioGroup>
          ) : (
            <p className="px-2 py-1.5 text-xs text-muted-foreground">
              Сохранённых отборов пока нет. Отбор запомнит условия из «Фильтров», колонки и порядок строк, чтобы открывать список сразу с ними.
            </p>
          )}
          <DropdownMenuSeparator />
          {saveAsNew}
        </DropdownMenuContent>
      </DropdownMenu>

      {changed && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" size="sm" className="shrink-0 max-md:px-2" title="Сохранить изменения отбора" aria-label="Сохранить изменения отбора">
              <Save aria-hidden className="md:hidden" />
              <span className="max-md:hidden [@container(min-width:880px)]:hidden">Изменения</span>
              <span className="hidden [@container(min-width:880px)]:inline">Сохранить изменения</span>
              <ChevronDown aria-hidden />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="max-w-80" onCloseAutoFocus={menuClosed}>
            {canEditSavedView(view, user) && (
              <DropdownMenuItem className={ROW} onSelect={() => run(saved.overwriteView(view.id))}>
                <Save className={ICON} aria-hidden /><span className="min-w-0 break-words">Обновить «{view.name}»</span>
              </DropdownMenuItem>
            )}
            {saveAsNew}
            <DropdownMenuSeparator />
            <DropdownMenuItem className={ROW} onSelect={() => onSelect(view.id)}>
              <Undo2 className={ICON} aria-hidden />Вернуть как было
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      )}

      {dialog?.kind === "save" && (
        <SaveViewDialog onClose={() => setDialog(null)} onSave={saved.saveCurrentAsView} onCloseAutoFocus={focusViews} />
      )}
      {dialog?.kind === "rename" && (
        <SaveViewDialog
          renamed={dialog.view.name}
          onClose={() => setDialog(null)}
          onSave={(name) => saved.renameView(dialog.view.id, name)}
          onCloseAutoFocus={focusViews}
        />
      )}
      {dialog?.kind === "delete" && (
        <AlertDialog open onOpenChange={(open) => { if (!open) setDialog(null) }}>
          <AlertDialogContent className="sm:max-w-[360px]" onCloseAutoFocus={focusViews}>
            <AlertDialogHeader>
              <AlertDialogTitle className="text-sm">Удалить отбор «{dialog.view.name}»?</AlertDialogTitle>
              <AlertDialogDescription className="text-xs">
                Записи списка останутся. Удалятся только сохранённые условия, колонки и порядок строк, восстановить их нельзя.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel className="h-8 text-xs">Отмена</AlertDialogCancel>
              <AlertDialogAction
                className="h-8 bg-destructive text-xs text-destructive-foreground hover:bg-destructive/90"
                onClick={() => run(saved.deleteView(dialog.view.id))}
              >
                Удалить
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      )}
    </>
  )
}
