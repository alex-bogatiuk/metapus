"use client"

import * as React from "react"
import { useSortable } from "@dnd-kit/sortable"
import { CSS } from "@dnd-kit/utilities"
import { X } from "lucide-react"
import { FadeText } from "@/components/ui/fade-text"
import { cn } from "@/lib/utils"
import { toast } from "sonner"
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuGroup,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
} from "@/components/ui/context-menu"
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import { useTabsStore, type Tab } from "@/stores/useTabsStore"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { getRouteIcon, getRouteKind, routeKindTint } from "@/lib/entity-icon"
import { copyText } from "@/lib/clipboard"
import { useFavorite, useFavoriteTitle } from "@/hooks/useFavorite"
import { useSameTargetDoubleClick } from "@/hooks/useSameTargetDoubleClick"

interface TabItemProps {
  tab: Tab
  isActive: boolean
  tabCount: number
  /** Px; none before the strip is measured. */
  width?: number
  /** The width it may be squeezed to while its neighbours still move, px. */
  narrowest?: number
  /** Whether a new width is reached by a movement. */
  animated: boolean
  onTabClick: (tab: Tab) => void
  onTabClose: (e: React.SyntheticEvent, tab: Tab) => void
  onCloseOthers: (keepId: string) => void
  onCloseRight: (id: string) => void
}

/** Color and border transitions for hover/active tab styling. */
const TAB_COLOR_TRANSITION =
  "background-color 150ms ease, color 150ms ease, border-color 150ms ease"
const TAB_WIDTH_TRANSITION =
  "flex-basis 200ms cubic-bezier(0.2, 0, 0, 1), min-width 200ms cubic-bezier(0.2, 0, 0, 1)"

/**
 * Browser-style divider on each tab's left edge, centred in the 2px strip gap.
 * Like Chrome, it hides wherever a filled tab already marks the boundary:
 * the first tab, the active or hovered tab, and the tab right after them.
 */
const TAB_SEPARATOR =
  "before:pointer-events-none before:absolute before:left-[-1.5px] before:top-1/2 before:h-4 before:w-px before:-translate-y-1/2 before:bg-border before:content-[''] before:transition-opacity before:duration-150 " +
  "first:before:opacity-0 hover:before:opacity-0 aria-[current=page]:before:opacity-0 " +
  "[:hover+&]:before:opacity-0 [[aria-current=page]+&]:before:opacity-0"

function tabClassName({
  isActive,
  isDragging,
  animated,
}: {
  isActive: boolean
  isDragging?: boolean
  animated: boolean
}) {
  return cn(
    "group relative flex h-7 shrink grow-0 basis-[9.5rem] items-center gap-1.5 rounded-md pl-2 pr-1.5 text-[13px] select-none focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/25",
    TAB_SEPARATOR,
    isActive
      ? "z-10 bg-accent font-medium text-foreground"
      : "text-muted-foreground hover:bg-muted hover:text-foreground",
    animated && "tab-enter",
    isDragging && "z-50 bg-popover shadow-floating ring-1 ring-border before:opacity-0",
  )
}

function TabTitle({ tab, isActive, closable }: { tab: Tab; isActive: boolean; closable: boolean }) {
  // Metadata may arrive after the tab opens; re-render so entity tabs pick up their icon.
  useMetadataStore((s) => s.loaded)
  return (
    <>
    {React.createElement(getRouteIcon(tab.url), {
      "aria-hidden": true,
      className: cn(
        "size-3.5 shrink-0 transition-opacity duration-150",
        routeKindTint[getRouteKind(tab.url)],
        isActive ? "opacity-100" : "opacity-75 group-hover:opacity-100",
      ),
    })}
    <FadeText active={isActive} text={`${tab.isDirty ? "● " : ""}${tab.title}`} className={cn(
      "flex-1 text-left transition-[margin] duration-150",
      // Takes half the place of the close button while that is hidden: any closer
      // to the edge, the fading end runs into the divider.
      closable && (isActive ? "mr-6" : "mr-3 group-hover:mr-6 group-focus-within:mr-6"),
    )}>
      {tab.isDirty && (
        <span className="mr-1 text-destructive">●</span>
      )}
      {tab.title}
    </FadeText>
    </>
  )
}

export const TabItem = React.memo(function TabItem({
  tab,
  isActive,
  tabCount,
  width,
  narrowest,
  animated,
  onTabClick,
  onTabClose,
  onCloseOthers,
  onCloseRight,
}: TabItemProps) {
  const [tooltipOpen, setTooltipOpen] = React.useState(false)
  const [menuOpen, setMenuOpen] = React.useState(false)
  const isClosing = useTabsStore((s) => s.closingTabIds.includes(tab.id))
  const { isFavorite, canToggle, toggle: toggleFavorite } = useFavorite(tab)
  useFavoriteTitle(tab, isActive)

  React.useEffect(() => {
    if (isClosing) setTooltipOpen(false)
  }, [isClosing])

  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({
    id: tab.id,
    disabled: isClosing,
    transition: {
      duration: 200,
      easing: "cubic-bezier(0.2, 0, 0, 1)",
    },
  })

  const style = React.useMemo<React.CSSProperties>(
    () => {
      if (isClosing) {
        return {
          flexBasis: 0,
          minWidth: 0,
          paddingLeft: 0,
          paddingRight: 0,
          marginRight: "-0.25rem",
          borderWidth: 0,
          opacity: 0,
          transform: "scale(0.92)",
          transition: "all 180ms cubic-bezier(0.32, 0.72, 0, 1)",
          pointerEvents: "none",
          overflow: "hidden",
        }
      }
      const colors = animated ? `${TAB_COLOR_TRANSITION}, ${TAB_WIDTH_TRANSITION}` : TAB_COLOR_TRANSITION
      return {
        flexBasis: width,
        minWidth: narrowest,
        // Translate-only: strips scaleX/scaleY that deform text and cause subpixel blur
        transform: CSS.Translate.toString(transform),
        // Only apply transform transition when dnd-kit specifies it (displaced neighbors).
        // During active drag or upon drop reordering, transition is undefined to avoid double displacement overshoot ("замах").
        transition: transition
          ? `${transition}, ${colors}`
          : colors,
        willChange: isDragging ? 'transform' : undefined,
      }
    },
    [isClosing, transform, transition, isDragging, width, narrowest, animated],
  )

  const handleTooltipOpen = (open: boolean) => setTooltipOpen(open && !isClosing && !isDragging && !menuOpen)

  // Close tooltip when context menu opens (right-click)
  const handleContextMenuOpen = React.useCallback((open: boolean) => {
    setMenuOpen(open)
    if (open) setTooltipOpen(false)
  }, [])

  const handleCopyUrl = React.useCallback(() => {
    void copyText(`${window.location.origin}${tab.url}`).then(copied => {
      if (copied) toast.success("Ссылка скопирована в буфер обмена")
      else toast.error("Не удалось скопировать ссылку")
    })
  }, [tab.url])

  // Whether the tab was already open when the current click sequence began: a double click
  // changes the bookmark only then, so double-clicking a background tab just opens it.
  const openAtFirstClick = React.useRef(false)
  const isDoubleClick = useSameTargetDoubleClick()
  const handleClick = React.useCallback(
    (e: React.MouseEvent) => {
      if (e.detail <= 1) openAtFirstClick.current = isActive
      onTabClick(tab)
    },
    [isActive, onTabClick, tab],
  )
  const handleDoubleClick = React.useCallback((e: React.MouseEvent) => {
    if (openAtFirstClick.current && canToggle && isDoubleClick(e)) toggleFavorite()
  }, [canToggle, toggleFavorite, isDoubleClick])

  const handleCloseKeyDown = React.useCallback(
    (e: React.KeyboardEvent) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault()
        onTabClose(e, tab)
      }
    },
    [onTabClose, tab],
  )

  return (
    // The tooltip hangs over the form's toolbar, so it must not hold the pointer.
    // The delay is Radix's own: a click on the tab cancels it.
    <TooltipProvider delayDuration={400} disableHoverableContent>
      <Tooltip open={tooltipOpen} onOpenChange={handleTooltipOpen}>
        <ContextMenu onOpenChange={handleContextMenuOpen}>
          <ContextMenuTrigger asChild>
            <TooltipTrigger asChild>
              <button
                ref={setNodeRef}
                type="button"
                data-tab-id={tab.id}
                data-dirty={tab.isDirty ? "true" : undefined}
                style={style}
                aria-label={`Вкладка: ${tab.title}${isFavorite ? ", в избранном" : ""}`}
                aria-current={isActive ? "page" : undefined}
                onClick={handleClick}
                onDoubleClick={handleDoubleClick}
                onAuxClick={(e) => {
                  if (e.button === 1) onTabClose(e, tab)
                }}
                className={tabClassName({
                  isActive,
                  isDragging,
                  animated,
                })}
                {...attributes}
                {...listeners}
              >
                {/* Inside the tab, by its icon: on the very edge it would read as the neighbour's border.
                    The tooltip, the menu and the name say in words what the colour means. */}
                {isFavorite && (
                  <span
                    aria-hidden
                    data-favorite-mark
                    className="absolute inset-y-[7px] left-[3px] w-[2.5px] rounded-full bg-[hsl(var(--palette-yellow))]"
                  />
                )}

                {/* Title + dirty indicator */}
                <TabTitle tab={tab} isActive={isActive} closable={tabCount > 1} />

                {/* Close button — show if not the only tab */}
                {tabCount > 1 && (
                  <span
                    role="button"
                    tabIndex={0}
                    onClick={(e) => onTabClose(e, tab)}
                    onKeyDown={handleCloseKeyDown}
                    onPointerDown={(e) => e.stopPropagation()}
                    className={cn(
                      "absolute right-1.5 top-[5px] flex size-[18px] items-center justify-center rounded-[5px] transition-[color,background-color,opacity] duration-150",
                      "hover:bg-foreground/10 hover:text-foreground",
                      isActive
                        ? "text-muted-foreground"
                        : "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 text-muted-foreground/60",
                    )}
                  >
                    <X className="size-3" />
                  </span>
                )}
              </button>
            </TooltipTrigger>
          </ContextMenuTrigger>
          <ContextMenuContent className="w-52">
            <ContextMenuGroup>
              <ContextMenuItem onClick={handleCopyUrl}>
                Копировать ссылку
              </ContextMenuItem>
              <ContextMenuItem onClick={toggleFavorite} disabled={!canToggle}>
                {isFavorite ? "Убрать из избранного" : "Добавить в избранное"}
              </ContextMenuItem>
            </ContextMenuGroup>
            <ContextMenuSeparator />
            <ContextMenuGroup>
              <ContextMenuItem
                onClick={() => onCloseOthers(tab.id)}
                disabled={tabCount <= 1}
              >
                Закрыть другие вкладки
              </ContextMenuItem>
              <ContextMenuItem
                onClick={() => onCloseRight(tab.id)}
              >
                Закрыть вкладки справа
              </ContextMenuItem>
            </ContextMenuGroup>
            <ContextMenuSeparator />
            <ContextMenuGroup>
              <ContextMenuItem
                onClick={(e) => onTabClose(e, tab)}
                disabled={tabCount <= 1}
                className="text-destructive focus:text-destructive"
              >
                Закрыть
              </ContextMenuItem>
            </ContextMenuGroup>
          </ContextMenuContent>
        </ContextMenu>
        <TooltipContent side="bottom" className="max-w-xs">
          {tab.title}
          {isFavorite && <div className="text-muted-foreground">В избранном</div>}
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  )
})
