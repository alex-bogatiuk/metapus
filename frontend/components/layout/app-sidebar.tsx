// frontend/components/layout/app-sidebar.tsx
"use client"

import { useProcessingNavigation } from "@/hooks/useProcessings"

import { useShallow } from "zustand/react/shallow"
import type { LucideIcon } from "lucide-react"
import {
  Bell,
  ChevronRight,
  Keyboard,
  LayoutDashboard,
  LogOut,
  MoreHorizontal,
  Puzzle,
  Settings,
  User,
} from "lucide-react"
import dynamic from "next/dynamic"
import { usePathname, useRouter } from "next/navigation"
import { useMemo, useState } from "react"

import { LogoIcon } from "@/components/icons/logo"
import { getEntityIcon, getNavItemIcon } from "@/lib/entity-icon"
import {
  MobileSectionDrill,
  SectionPanel,
  isItemCurrent,
  type ResolvedSectionItem,
  type ResolvedNavSection,
} from "@/components/layout/section-panel"
import { FAVORITES_BUTTON_ID, usePersonalSections } from "@/components/layout/personal-sections"
import { UnreadBadge, unreadLabel } from "@/components/layout/unread-badge"
import { withoutRepeatedSections } from "@/lib/navigation-areas"
import { Badge } from "@/components/ui/badge"
import { ClippedTextTooltip, FadeText } from "@/components/ui/fade-text"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  SidebarRail,
  useSidebar,
} from "@/components/ui/sidebar"
import { useHasRoomForPanel } from "@/hooks/use-mobile"
import { usePermissions } from "@/hooks/use-permissions"
import { api } from "@/lib/api"
import { getTabIdFromHref } from "@/lib/command-intent"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { formatCombo } from "@/lib/keyboard-utils"
import { allowed, entityCreatePermission, entityEntryRoute, entryAllowed, entityReadPermission } from "@/lib/navigation-access"
import { takeVisitSnapshot } from "@/lib/recent-visits"
import { useAuthStore } from "@/stores/useAuthStore"
import { hasDocumentCapability } from "@/lib/document-capabilities"
import { entityOptionState, optionAllowsEntry, optionState } from "@/lib/option-access"
import { useOptionAccess } from "@/stores/useOptionsStore"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useNotificationStore } from "@/stores/useNotificationStore"
import { useRecentStore } from "@/stores/useRecentStore"
import { runShortcut } from "@/stores/useShortcutStore"
import { useTabsStore } from "@/stores/useTabsStore"
import { useUserPrefsStore } from "@/stores/useUserPrefsStore"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@radix-ui/react-collapsible"

const UserPreferencesDialog = dynamic(
  () => import("@/components/shared/user-preferences-dialog").then((m) => m.UserPreferencesDialog),
  { ssr: false },
)

// ── Navigation structure ────────────────────────────────────────────────

/** A flat navigation item (Главное) */
interface NavItem {
  title: string
  url: string
  icon: LucideIcon
}

/** Flat top-level items that create tabs directly. */
const navFlat: NavItem[] = [
  { title: "Главное", url: "/", icon: LayoutDashboard },
]

export function AppSidebar({ ...props }: React.ComponentProps<typeof Sidebar>) {
  const pathname = usePathname()
  const router = useRouter()
  const openTab = useTabsStore((s) => s.openTab)
  const permissions = usePermissions()
  const { sections: navSections } = useProcessingNavigation()
  const user = useAuthStore((s) => s.user)
  const logout = useAuthStore((s) => s.logout)
  const metadata = useMetadataStore(useShallow((state) => ({ entities: state.entities, byKey: state.byKey, byRoute: state.byRoute, loaded: state.loaded })))
  const { entities, byKey: entitiesByKey } = metadata
  const options = useOptionAccess()
  const [prefsOpen, setPrefsOpen] = useState(false)
  const [activeSectionTitle, setActiveSectionTitle] = useState<string | null>(null)
  const [enteredFrom, setEnteredFrom] = useState<string | null>(null)
  const panelPinned = useUserPrefsStore((s) => s.interface.sectionPanelPinned ?? false)
  /** The section in the pinned panel and the page it was shown on. */
  const [docked, setDocked] = useState<{ title: string; path: string } | null>(null)
  const { isMobile, open: menuExpanded, setOpenMobile } = useSidebar()
  const roomForPanel = useHasRoomForPanel(menuExpanded)
  const unreadCount = useNotificationStore((s) => s.unreadCount)
  const setPanelOpen = useNotificationStore((s) => s.setPanelOpen)

  // ── Resolve section groups from metadata ───────────────────────────
  // An entity item without an explicit permission needs the entity's read
  // permission; groups and sections left without items are not shown.
  const resolvedSections = useMemo(() => {
    return withoutRepeatedSections([...navSections]
      .sort((a, b) => Number(a.last ?? false) - Number(b.last ?? false))
      .map((section): ResolvedNavSection => ({
        title: section.title,
        icon: section.icon,
        groups: section.groups
          .map((group) => {
            const resolvedItems = group.items.flatMap((item): ResolvedSectionItem[] => {
              const entity = entitiesByKey[item.entityKey]
              const entry = item.url && entityEntryRoute(item.url)
              if ((entity || entry) && !optionAllowsEntry(entityOptionState(
                entity?.key ?? (entry || item.entityKey), metadata, options,
              ))) return []
              if (!optionAllowsEntry(optionState(item.option, options))) return []
              if (!entryAllowed({ permission: item.permission ?? entityReadPermission(entity), lists: item.lists }, entities, permissions.has)) return []
              if (item.url) {
                return [{ title: item.fallback, url: item.url, covers: item.covers, description: item.description, icon: getNavItemIcon(item.entityKey, item.url) }]
              }
              if (!entity || entity.type === "processing" || entity.type === "register") return []
              const title = entity.presentation.plural
              const route = entity.routePrefix ?? entity.key
              const url = buildEntityUrlByRoute(route, entity.type)
              const mayCreate = (item.create ?? entity.type === "catalog") && allowed(entityCreatePermission(entity), permissions.has)
                && (entity.type !== "document" || hasDocumentCapability(entity.capabilities, "create"))
              const create = mayCreate
                ? { label: `Создать: ${entity.presentation.singular}`, url: buildEntityUrlByRoute(route, entity.type, undefined, "new") }
                : undefined
              return [{ title, url, description: item.description, icon: getEntityIcon(item.entityKey), create }]
            })
            return { label: group.label, items: resolvedItems }
          })
          .filter((group) => group.items.length > 0),
      }))
      .filter((section) => section.groups.length > 0))
  }, [navSections, entities, entitiesByKey, metadata, options, permissions])
  // The user's own sections stand apart from the areas of work, at the bottom of the menu.
  const [visits, setVisits] = useState(() => takeVisitSnapshot([]))
  const { recent, favorites } = usePersonalSections(visits)
  const personalSections = [recent, favorites]
  const allSections = [...resolvedSections, ...personalSections]
  const activeSection = allSections.find((section) => section.title === activeSectionTitle) ?? null

  // ── Dynamic extension items from metadata ─────────────────────────────
  // Entities not covered by the registered navigation appear here
  // automatically, for users with their read permission.
  const extensionItems = useMemo(() => {
    // Collect all entity keys already in the registered navigation
    const coveredKeys = new Set<string>()
    for (const section of navSections) {
      for (const group of section.groups) {
        for (const item of group.items) {
          coveredKeys.add(item.entityKey)
        }
      }
    }

    return entities
      .filter((e) => !coveredKeys.has(e.key) && allowed(entityReadPermission(e), permissions.has)
        && optionAllowsEntry(entityOptionState(e.key, metadata, options)))
      .flatMap((e) => {
        if (e.type !== "catalog" && e.type !== "document") return []
        const prefix = e.routePrefix ?? e.key
        const title = e.presentation?.plural ?? e.name
        const url = buildEntityUrlByRoute(prefix, e.type)
        return [{ title, url }]
      })
  }, [navSections, entities, metadata, options, permissions])

  const isActive = (url: string) =>
    url === "/" ? pathname === "/" : pathname.startsWith(url)

  // A page several sections list is marked in the one the user came from, otherwise in the first.
  const pageSections = resolvedSections.filter((section) =>
    section.groups.some((g) => g.items.some((item) => isItemCurrent(item, pathname))))
  const currentSection = pageSections.find((section) => section.title === enteredFrom) ?? pageSections[0]

  // A pinned panel shows the section chosen on this page and follows the page to its own section.
  // «Недавнее» and «Избранное» hold pages of every section, so they stay until another one is
  // chosen. A page outside the menu, such as «Главное», leaves the section that was there. Until the
  // metadata is in, the column stands empty, so the page does not move when it comes.
  const panelDocked = panelPinned && roomForPanel && (!metadata.loaded || resolvedSections.length > 0)
  const chosenSection = allSections.find((section) => section.title === docked?.title)
  const keepsChosen = docked?.path === pathname || personalSections.some((section) => section === chosenSection)
  const dockedSection = (keepsChosen ? chosenSection : undefined) ?? currentSection ?? chosenSection ?? resolvedSections[0] ?? null
  if (panelDocked && metadata.loaded && dockedSection && (docked?.title !== dockedSection.title || docked.path !== pathname)) {
    setDocked({ title: dockedSection.title, path: pathname })
  }
  const shownSection = panelDocked ? dockedSection : activeSection
  const isSectionActive = (section: ResolvedNavSection) => section === currentSection || section === shownSection

  const chooseSection = (title: string) => {
    if (panelDocked) setDocked({ title, path: pathname })
    else setActiveSectionTitle((prev) => (prev === title ? null : title))
  }

  /** Opens «Недавнее» with the latest visits; they keep their order while it is open. */
  const showRecent = (open: (title: string) => void) => {
    setVisits(takeVisitSnapshot(useRecentStore.getState().items))
    open(recent.title)
  }

  const setPanelPinned = (pinned: boolean) => {
    if (pinned && activeSection) setDocked({ title: activeSection.title, path: pathname })
    setActiveSectionTitle(null)
    useUserPrefsStore.getState().updateInterface({ sectionPanelPinned: pinned })
  }

  /** Opens a tab (singleton) and navigates. */
  const handleNavClick = (
    e: React.MouseEvent,
    item: { title: string; url: string }
  ) => {
    e.preventDefault()

    openTab({
      id: getTabIdFromHref(item.url),
      title: item.title,
      url: item.url,
    })

    router.push(item.url)
    // On phones the sidebar is a drawer over the page: close it once the user picked where to go.
    if (isMobile) setOpenMobile(false)
  }

  /** Opens a page, or the form of a new object, from a section. */
  const handleSectionClick = (e: React.MouseEvent, item: { title?: string; url: string }, section: string) => {
    setEnteredFrom(section)
    if (item.title) return handleNavClick(e, { title: item.title, url: item.url })
    // The form names its tab itself, as after the list's «Создать».
    e.preventDefault()
    router.push(item.url)
    if (isMobile) setOpenMobile(false)
  }

  const handleLogout = async () => {
    try {
      await api.auth.logout()
    } catch {
      // ignore — we still want to clear local state
    }
    logout()
    router.replace("/login")
  }

  return (
    <>
      <Sidebar collapsible="icon" variant="inset" {...props}>
        <SidebarHeader>
          <SidebarMenu>
            <SidebarMenuItem>
              <SidebarMenuButton
                size="lg"
                asChild
                onClick={(e: React.MouseEvent) =>
                  handleNavClick(e, { title: "Главное", url: "/" })
                }
              >
                {/* eslint-disable-next-line @next/next/no-html-link-for-pages */}
                <a href="/" className="group-data-[state=collapsed]:justify-center group-data-[state=collapsed]:!gap-0">
                  <div className="flex aspect-square size-8 items-center justify-center overflow-hidden rounded-lg transition-transform duration-200 group-data-[state=collapsed]:scale-75">
                    <LogoIcon size={32} />
                  </div>
                  <div className="grid flex-1 text-left text-sm leading-tight group-data-[state=collapsed]:hidden">
                    <span className="truncate font-semibold">Metapus</span>
                    <span className="truncate text-xs text-muted-foreground">
                      ERP Platform
                    </span>
                  </div>
                </a>
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarHeader>

        <MobileSectionDrill sections={allSections} currentPath={pathname} onItemClick={handleSectionClick}>{(openSection) => (
        <SidebarContent>

          {/* ── Top flat items (Главное) ── */}
          <SidebarGroup>
            <SidebarGroupLabel>Навигация</SidebarGroupLabel>
            <SidebarGroupContent>
              <SidebarMenu>
                {navFlat.map((item) => (
                  <SidebarMenuItem key={item.url}>
                    <SidebarMenuButton
                      asChild
                      isActive={isActive(item.url)}
                      tooltip={item.title}
                    >
                      <a
                        href={item.url}
                        onClick={(e) => handleNavClick(e, item)}
                      >
                        <item.icon />
                        <FadeText active={isActive(item.url)}>{item.title}</FadeText>
                      </a>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                ))}

                {/* ── Section buttons (open companion panel) ── */}
                {resolvedSections.map((section) => (
                  <SidebarMenuItem key={section.title}>
                    <SidebarMenuButton
                      tooltip={section.title}
                      isActive={isSectionActive(section)}
                      onClick={() => (isMobile ? openSection : chooseSection)(section.title)}
                    >
                      <section.icon />
                      <FadeText active={isSectionActive(section)}>{section.title}</FadeText>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                ))}
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>

          {/* ── Extensions (auto-discovered from metadata) ── */}
          {extensionItems.length > 0 && (
            <SidebarGroup>
              <SidebarGroupLabel>Расширения</SidebarGroupLabel>
              <SidebarGroupContent>
                <SidebarMenu>
                  <Collapsible
                    asChild
                    defaultOpen={extensionItems.some(c => pathname.startsWith(c.url))}
                    className="group/collapsible"
                  >
                    <SidebarMenuItem>
                      <CollapsibleTrigger asChild>
                        <SidebarMenuButton tooltip="Расширения">
                          <Puzzle />
                          <span>Расширения</span>
                          <ChevronRight className="ml-auto h-4 w-4 transition-transform duration-200 group-data-[state=open]/collapsible:rotate-90" />
                        </SidebarMenuButton>
                      </CollapsibleTrigger>
                      <CollapsibleContent>
                        <SidebarMenuSub>
                          {extensionItems.map((child) => (
                            <SidebarMenuSubItem key={child.url}>
                              <ClippedTextTooltip>
                                <SidebarMenuSubButton
                                  asChild
                                  isActive={pathname.startsWith(child.url)}
                                >
                                  <a
                                    href={child.url}
                                    onClick={(e) => handleNavClick(e, child)}
                                  >
                                    <FadeText>{child.title}</FadeText>
                                  </a>
                                </SidebarMenuSubButton>
                              </ClippedTextTooltip>
                            </SidebarMenuSubItem>
                          ))}
                        </SidebarMenuSub>
                      </CollapsibleContent>
                    </SidebarMenuItem>
                  </Collapsible>
                </SidebarMenu>
              </SidebarGroupContent>
            </SidebarGroup>
          )}

          <SidebarGroup className="mt-auto">
            <SidebarGroupContent>
              <SidebarMenu>
                {personalSections.map((section) => (
                  <SidebarMenuItem key={section.title}>
                    <SidebarMenuButton
                      id={section === favorites ? FAVORITES_BUTTON_ID : undefined}
                      tooltip={section.title}
                      isActive={section === shownSection}
                      onClick={() => {
                        const open = isMobile ? openSection : chooseSection
                        if (section === recent) showRecent(open)
                        else open(section.title)
                      }}
                    >
                      <section.icon />
                      <FadeText active={section === shownSection}>{section.title}</FadeText>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                ))}

                {/* Keeps the keys that open the list of shortcuts in sight. A phone has no keyboard. */}
                {!isMobile && (
                  <SidebarMenuItem>
                    <SidebarMenuButton
                      type="button"
                      aria-haspopup="dialog"
                      tooltip={`Горячие клавиши (${formatCombo("mod+/")})`}
                      onClick={() => runShortcut("general.help")}
                    >
                      <Keyboard />
                      <FadeText className="flex-1">Горячие клавиши</FadeText>
                      <kbd className="-ml-1 shrink-0 font-sans text-[11px] tracking-tight text-muted-foreground group-data-[collapsible=icon]:hidden">
                        {formatCombo("mod+/")}
                      </kbd>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                )}
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
        </SidebarContent>
        )}</MobileSectionDrill>

        {/* ── User Profile Footer ── */}
        <SidebarFooter>
          <SidebarMenu>
            <SidebarMenuItem>
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <SidebarMenuButton
                    size="lg"
                    className="data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground"
                    tooltip={unreadCount > 0 ? `Пользователь, ${unreadLabel(unreadCount)}` : "Пользователь"}
                  >
                    <div className="flex aspect-square size-8 items-center justify-center rounded-full bg-muted border border-border">
                      <User className="h-4 w-4 text-foreground" />
                    </div>
                    <div className="grid flex-1 text-left text-sm leading-tight">
                      <FadeText className="font-semibold text-sm">
                        {user?.fullName || "Пользователь"}
                      </FadeText>
                      <FadeText className="text-xs text-muted-foreground">
                        {user?.email || ""}
                      </FadeText>
                    </div>
                    {unreadCount > 0 && <span className="sr-only">, {unreadLabel(unreadCount)}</span>}
                    <MoreHorizontal className="ml-auto h-4 w-4 text-muted-foreground" />
                  </SidebarMenuButton>
                </DropdownMenuTrigger>
                <DropdownMenuContent
                  className="w-56"
                  side="top"
                  align="end"
                  sideOffset={4}
                >
                  <DropdownMenuItem className="gap-2" onSelect={() => {
                    if (isMobile) setOpenMobile(false)
                    setPanelOpen(true)
                  }}>
                    <Bell className="h-4 w-4" />
                    <span className="flex-1">Уведомления</span>
                    {unreadCount > 0 && (
                      <Badge
                        variant="destructive"
                        className="ml-auto h-5 min-w-[1.25rem] justify-center px-1 text-[10px]"
                      >
                        {unreadCount > 99 ? "99+" : unreadCount}
                      </Badge>
                    )}
                  </DropdownMenuItem>
                  <DropdownMenuItem className="gap-2" onSelect={() => setPrefsOpen(true)}>
                    <Settings className="h-4 w-4" />
                    Настройки профиля
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem className="gap-2 text-destructive focus:text-destructive" onClick={handleLogout}>
                    <LogOut className="h-4 w-4" />
                    Выйти
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
              {/* The avatar's box again, beside the button: the button clips what sticks out of it.
                  The number is held at the right and grows over the avatar, not over the name. */}
              <div className="pointer-events-none absolute left-2 top-2 size-8 group-data-[collapsible=icon]:left-0 group-data-[collapsible=icon]:top-0">
                <UnreadBadge className="-right-1 -top-1 ring-sidebar" />
              </div>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarFooter>

        {/* The edge stands before the page: past a pinned panel, by its width (w-80). */}
        <SidebarRail className={panelDocked ? "-mr-80" : undefined} />
      </Sidebar>

      {/* ── Section Panel (companion, non-modal; pinned, a column before the page) ── */}
      <SectionPanel
        section={shownSection}
        open={panelDocked || (!!activeSection && !isMobile)}
        docked={panelDocked}
        onPinnedChange={roomForPanel ? setPanelPinned : undefined}
        onClose={() => setActiveSectionTitle(null)}
        onItemClick={handleSectionClick}
        currentPath={pathname}
      />

      <UserPreferencesDialog open={prefsOpen} onOpenChange={setPrefsOpen} />
    </>
  )
}
