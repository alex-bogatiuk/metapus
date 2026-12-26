// frontend/components/layout/section-panel.tsx
"use client"

import { useEffect, useRef, useCallback, useState, type ReactNode } from "react"
import type { LucideIcon } from "lucide-react"
import { ChevronLeft, Pin, Plus, X } from "lucide-react"
import { ClippedTextTooltip, FadeText } from "@/components/ui/fade-text"
import { ScrollArea } from "@/components/ui/scroll-area"
import { SidebarContent, useSidebar } from "@/components/ui/sidebar"
import { cn } from "@/lib/utils"

// ── Types ────────────────────────────────────────────────────────────────

export type { NavSection, NavSectionGroup, NavSectionItem } from "@/lib/navigation"

/** Resolved version with titles/urls computed from metadata */
export interface ResolvedSectionItem {
  title: string
  url: string
  /** URL prefixes of pages opened from this one */
  covers?: string[]
  description?: string
  icon?: LucideIcon
  /** The form of a new object, for a user who may create one */
  create?: { label: string; url: string }
}

export interface ResolvedSectionGroup {
  label: string
  items: ResolvedSectionItem[]
}

export interface ResolvedNavSection {
  title: string
  icon: LucideIcon
  groups: ResolvedSectionGroup[]
}

/** Whether the page on screen is the item's own or one opened from it. */
export function isItemCurrent(item: Pick<ResolvedSectionItem, "url" | "covers">, path: string): boolean {
  return [item.url, ...(item.covers ?? [])].some((url) => path.startsWith(url))
}

// ── Shared list ──────────────────────────────────────────────────────────

type ItemClick = (e: React.MouseEvent, item: { title?: string; url: string }) => void
type SectionItemClick = (e: React.MouseEvent, item: { title?: string; url: string }, section: string) => void

/**
 * Groups of a section as a one-column menu: icon, title, optional description.
 * Used by the desktop companion panel and by the drill-down inside the mobile drawer,
 * so a section reads the same everywhere. `touch` gives rows a 44px target.
 * The button of a new object waits for the pointer or the focus on its row; where there
 * is no hover it stays in sight.
 */
function SectionGroups({ groups, currentPath, onItemClick, touch = false }: {
  groups: ResolvedSectionGroup[]
  currentPath: string
  onItemClick: ItemClick
  touch?: boolean
}) {
  const visible = groups.filter((g) => g.items.length > 0)
  if (visible.length === 0) {
    return <p className="py-8 text-center text-sm text-muted-foreground">В этом разделе пока нет доступных пунктов</p>
  }
  return (
    <div className="flex flex-col gap-4">
      {visible.map((group) => (
        <div key={group.label}>
          <h3 className="px-2 pb-1 text-xs font-medium text-muted-foreground">{group.label}</h3>
          <ul className="flex flex-col gap-px">
            {group.items.map((item) => {
              const isActive = isItemCurrent(item, currentPath)
              return (
                <li key={item.url} className="group/item relative">
                  <ClippedTextTooltip>
                    <a
                      href={item.url}
                      onClick={(e) => onItemClick(e, item)}
                      aria-current={isActive ? "page" : undefined}
                      className={cn(
                        "flex min-w-0 items-center gap-3 rounded-md px-2 text-left text-sm transition-colors",
                        "focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/25",
                        touch ? "min-h-11 py-1.5" : "min-h-9 py-1",
                        // The place of the button is kept, so nothing moves when it shows.
                        item.create && (touch ? "pr-12" : "pr-10"),
                        isActive
                          ? "bg-sidebar-accent font-medium text-sidebar-accent-foreground"
                          : "text-sidebar-foreground group-hover/item:bg-sidebar-accent group-hover/item:text-sidebar-accent-foreground",
                      )}
                    >
                      {item.icon && (
                        <span
                          aria-hidden
                          className={cn(
                            "flex size-7 shrink-0 items-center justify-center rounded-md border border-border bg-card shadow-control [&_svg]:size-4",
                            isActive ? "text-foreground" : "text-muted-foreground group-hover/item:text-foreground",
                          )}
                        >
                          <item.icon />
                        </span>
                      )}
                      <span className="min-w-0 flex-1">
                        {touch
                          ? <span className="block leading-snug">{item.title}</span>
                          : <FadeText active={isActive} className="block">{item.title}</FadeText>}
                        {item.description && (
                          <FadeText className="block text-xs font-normal text-muted-foreground">{item.description}</FadeText>
                        )}
                      </span>
                    </a>
                  </ClippedTextTooltip>
                  {item.create && (
                    <a
                      href={item.create.url}
                      onClick={(e) => onItemClick(e, { url: item.create!.url })}
                      aria-label={item.create.label}
                      title={item.create.label}
                      className={cn(
                        "absolute right-0 top-1/2 flex -translate-y-1/2 items-center justify-center rounded-md text-muted-foreground",
                        "hover:bg-foreground/10 hover:text-foreground focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/25",
                        touch
                          ? "size-11"
                          // Hidden with opacity, not visibility, so Tab still reaches it.
                          : "size-9 opacity-0 focus-visible:opacity-100 group-hover/item:opacity-100 group-focus-within/item:opacity-100 [@media(hover:none)]:opacity-100",
                      )}
                    >
                      <Plus aria-hidden className="size-4" />
                    </a>
                  )}
                </li>
              )
            })}
          </ul>
        </div>
      ))}
    </div>
  )
}

// ── Desktop: companion panel ─────────────────────────────────────────────

const headerButton = "flex size-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-sidebar-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/25"

interface SectionPanelProps {
  section: ResolvedNavSection | null
  open: boolean
  /** The panel is a column beside the page: it stays after a choice and has no backdrop. */
  docked: boolean
  /** Pins the panel or lets it go; absent where the window has no room for a pinned one. */
  onPinnedChange?: (pinned: boolean) => void
  onClose: () => void
  onItemClick: SectionItemClick
  currentPath: string
}

export function SectionPanel({
  section,
  open,
  docked,
  onPinnedChange,
  onClose,
  onItemClick,
  currentPath,
}: SectionPanelProps) {
  const panelRef = useRef<HTMLDivElement>(null)
  const { state: sidebarState } = useSidebar()
  // The panel starts where the page's sheet does. A collapsed inset sidebar is wider than its
  // icons: 1rem of padding around them, then the sheet's own 0.5rem margin (see SidebarInset).
  const panelLeft = sidebarState === "collapsed"
    ? "calc(var(--sidebar-width-icon, 3rem) + 1.5rem)"
    : "var(--sidebar-width, 14rem)"

  // Close on Escape
  const handleKeyDown = useCallback(
    (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose()
    },
    [onClose],
  )

  useEffect(() => {
    if (open && !docked) {
      document.addEventListener("keydown", handleKeyDown)
      return () => document.removeEventListener("keydown", handleKeyDown)
    }
  }, [open, docked, handleKeyDown])

  const handleItemClick: ItemClick = (e, item) => {
    if (section) onItemClick(e, item, section.title)
    if (!docked) onClose()
  }

  const Icon = section?.icon

  return (
    <>
      {/* Backdrop over the page only, never over the sidebar. On narrow windows the panel
          covers most of the page, so the page is dimmed to show it is not interactive. */}
      {open && !docked && (
        <div
          className="fixed inset-0 z-40 bg-scrim/25 xl:bg-transparent"
          style={{ left: panelLeft }}
          onClick={onClose}
          aria-hidden
        />
      )}

      {/* Companion panel — slides out from the sidebar edge and never runs past the window.
          Pinned, the same element takes a column between the sidebar and the page. */}
      <div
        ref={panelRef}
        className={cn(
          "flex flex-col bg-sidebar",
          docked
            // SidebarRail in AppSidebar counts on this width.
            ? "h-svh w-80 shrink-0"
            : [
              "fixed top-0 bottom-0 z-40 border-r border-border shadow-floating",
              "transition-[transform,visibility] duration-200 ease-out",
              open
                ? "translate-x-0 visible"
                : "-translate-x-full invisible pointer-events-none",
            ],
        )}
        style={docked ? undefined : { left: panelLeft, width: `min(22rem, calc(100vw - ${panelLeft}))` }}
        role={docked ? "navigation" : "dialog"}
        aria-label={section?.title ?? "Панель навигации"}
      >
        {section && (
          <>
            <div className="flex items-center gap-3 border-b border-border px-4 pb-3 pt-4">
              {Icon && (
                <div className="flex size-8 shrink-0 items-center justify-center rounded-lg border border-border bg-card text-foreground shadow-control">
                  <Icon className="size-4" />
                </div>
              )}
              <FadeText as="h2" className="flex-1 text-base font-semibold text-foreground">
                {section.title}
              </FadeText>
              <div className="flex shrink-0 items-center gap-1">
                {onPinnedChange && (
                  <button
                    type="button"
                    onClick={() => onPinnedChange(!docked)}
                    className={cn(headerButton, docked && "bg-sidebar-accent text-foreground")}
                    aria-label="Закрепить панель"
                    aria-pressed={docked}
                    title={docked ? "Открепить панель" : "Закрепить панель рядом со страницей"}
                  >
                    <Pin aria-hidden className={cn("size-4", docked && "fill-current")} />
                  </button>
                )}
                {!docked && (
                  <button type="button" onClick={onClose} className={headerButton} aria-label="Закрыть">
                    <X className="size-4" />
                  </button>
                )}
              </div>
            </div>

            {/* Radix sizes the viewport's content by its longest line; keep it to the panel's width. */}
            <ScrollArea className={cn("flex-1 [&_[data-radix-scroll-area-viewport]>div]:!block [&_[data-radix-scroll-area-viewport]>div]:!min-w-0",
              // The edge that folds the menu lies over the last 8px: the scrollbar stands before it.
              docked && "mr-2")}>
              <div className="px-2 py-3">
                <SectionGroups groups={section.groups} currentPath={currentPath} onItemClick={handleItemClick} />
              </div>
            </ScrollArea>
          </>
        )}
      </div>
    </>
  )
}

// ── Mobile: drill-down inside the sidebar drawer ─────────────────────────

/**
 * On phones the sidebar is a drawer, so a section opens inside it as its own screen
 * with a way back, instead of a panel beside a sidebar that is not there.
 * The state lives in this component: the drawer unmounts its content when it closes,
 * so the next time it opens on the main menu.
 */
export function MobileSectionDrill({ children, currentPath, onItemClick, sections }: {
  children: (openSection: (title: string) => void) => ReactNode
  sections: ResolvedNavSection[]
  currentPath: string
  onItemClick: SectionItemClick
}) {
  const [title, setTitle] = useState<string | null>(null)
  const section = sections.find((item) => item.title === title)
  if (!section) return <>{children(setTitle)}</>
  const Icon = section.icon
  return (
    <SidebarContent className="gap-0">
      <div className="flex items-center gap-1 px-2 pt-1">
        <button
          type="button"
          onClick={() => setTitle(null)}
          className="-ml-1 flex min-h-11 items-center gap-1 rounded-md px-2 text-sm text-muted-foreground transition-colors hover:bg-sidebar-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/25"
        >
          <ChevronLeft className="size-4" />
          Меню
        </button>
      </div>
      <div className="flex items-center gap-2.5 px-4 pb-3 pt-1">
        <span aria-hidden className="flex size-8 shrink-0 items-center justify-center rounded-lg border border-border bg-card text-foreground shadow-control [&_svg]:size-4"><Icon /></span>
        <FadeText as="h2" className="text-base font-semibold text-foreground">{section.title}</FadeText>
      </div>
      <div className="px-2 pb-4">
        <SectionGroups groups={section.groups} currentPath={currentPath} onItemClick={(e, item) => onItemClick(e, item, section.title)} touch />
      </div>
    </SidebarContent>
  )
}
