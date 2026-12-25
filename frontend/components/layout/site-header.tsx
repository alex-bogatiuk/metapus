"use client"

import * as React from "react"
import { useRouter } from "next/navigation"
import { Button } from "@/components/ui/button"
import { SidebarTrigger } from "@/components/ui/sidebar"
import {
    Tooltip,
    TooltipContent,
    TooltipProvider,
    TooltipTrigger,
} from "@/components/ui/tooltip"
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
import { useTabsStore, type Tab } from "@/stores/useTabsStore"
import { useCloseTab } from "@/hooks/useCloseTab"
import { useBeforeUnload } from "@/hooks/useBeforeUnload"
import { TabBar } from "./tab-bar"
import { TabOverflow } from "./tab-overflow"
import { NotificationPanel } from "./notification-panel"
import { UnreadBadge, unreadLabel } from "./unread-badge"
import { useNotificationStore } from "@/stores/useNotificationStore"
import { useRecentStore } from "@/stores/useRecentStore"
import { useShortcut } from "@/hooks/useShortcut"
import { formatCombo } from "@/lib/keyboard-utils"
import { useCommandPaletteStore } from "@/stores/useCommandPaletteStore"
import { Search } from "lucide-react"

/** Pending close state — single tab or batch (with dirty-tab list). */
type PendingClose =
    | { kind: "single"; tabId: string }
    | { kind: "batch"; dirtyTabs: Tab[]; action: () => void }

export function SiteHeader() {
    const router = useRouter()
    const tabs = useTabsStore((s) => s.tabs)
    const activeTabId = useTabsStore((s) => s.activeTabId)
    const setActiveTab = useTabsStore((s) => s.setActiveTab)
    const { closeOne, closeOthers, closeRight, closeAll } = useCloseTab()

    const [pendingClose, setPendingClose] = React.useState<PendingClose | null>(null)

    // M13: Protect all dirty tabs from accidental F5 / browser close
    useBeforeUnload(tabs.some((t) => t.isDirty))

    // ── Tab click / close handlers ──

    const handleTabClick = React.useCallback(
        (tab: Tab) => {
            // The open tab is already on screen; a double click on it changes its bookmark (see TabItem).
            if (tab.id === activeTabId) return
            setActiveTab(tab.id)
            // Record tab activation as recent visit (updates visitedAt)
            if (tab.id !== "/") {
                useRecentStore.getState().addRecent({ url: tab.url, title: tab.title })
            }
            router.push(tab.url)
        },
        [activeTabId, setActiveTab, router],
    )

    const handleTabClose = React.useCallback(
        (e: React.SyntheticEvent, tab: Tab) => {
            e.stopPropagation()
            if (tab.isDirty) {
                setPendingClose({ kind: "single", tabId: tab.id })
                return
            }
            closeOne(tab.id)
        },
        [closeOne],
    )

    /** Batch close with dirty-check: shows confirmation if any dirty tabs. */
    const batchCloseWithDirtyCheck = React.useCallback(
        (tabsToClose: Tab[], action: () => void) => {
            const dirtyTabs = tabsToClose.filter((t) => t.isDirty)
            if (dirtyTabs.length > 0) {
                setPendingClose({ kind: "batch", dirtyTabs, action })
                return
            }
            action()
        },
        [],
    )

    const handleCloseOthers = React.useCallback(
        (keepId: string) => {
            const toClose = tabs.filter((t) => t.id !== keepId)
            batchCloseWithDirtyCheck(toClose, () => closeOthers(keepId))
        },
        [tabs, closeOthers, batchCloseWithDirtyCheck],
    )

    const handleCloseRight = React.useCallback(
        (id: string) => {
            const idx = tabs.findIndex((t) => t.id === id)
            const toClose = tabs.slice(idx + 1)
            batchCloseWithDirtyCheck(toClose, () => closeRight(id))
        },
        [tabs, closeRight, batchCloseWithDirtyCheck],
    )

    const handleCloseAll = React.useCallback(() => {
        const toClose = tabs.filter((t) => t.id !== "/")
        batchCloseWithDirtyCheck(toClose, () => closeAll())
    }, [tabs, closeAll, batchCloseWithDirtyCheck])

    // ── Confirm / cancel dirty-close ──

    const handleConfirmClose = () => {
        if (!pendingClose) return
        if (pendingClose.kind === "single") {
            closeOne(pendingClose.tabId)
        } else {
            pendingClose.action()
        }
        setPendingClose(null)
    }

    // ── Resolve dialog text ──

    const dialogText = React.useMemo(() => {
        if (!pendingClose) return { title: "", body: "" }
        if (pendingClose.kind === "single") {
            const tab = tabs.find((t) => t.id === pendingClose.tabId)
            return {
                title: "Несохранённые изменения",
                body: `Во вкладке «${tab?.title ?? ""}» есть несохранённые изменения. Закрыть без сохранения?`,
            }
        }
        const n = pendingClose.dirtyTabs.length
        return {
            title: "Несохранённые изменения",
            body: `Есть несохранённые изменения в ${n} ${n === 1 ? "вкладке" : "вкладках"}. Закрыть без сохранения?`,
        }
    }, [pendingClose, tabs])

    // ── Keyboard shortcuts (centralized via useShortcut) ──

    const handleCloseActiveTab = React.useCallback(() => {
        const active = tabs.find((t) => t.id === activeTabId)
        if (active) {
            if (active.isDirty) {
                setPendingClose({ kind: "single", tabId: active.id })
            } else {
                closeOne(active.id)
            }
        }
    }, [tabs, activeTabId, closeOne])

    const handlePrevTab = React.useCallback(() => {
        const idx = tabs.findIndex((t) => t.id === activeTabId)
        if (idx > 0) {
            const prev = tabs[idx - 1]
            setActiveTab(prev.id)
            router.push(prev.url)
        }
    }, [tabs, activeTabId, setActiveTab, router])

    const handleNextTab = React.useCallback(() => {
        const idx = tabs.findIndex((t) => t.id === activeTabId)
        if (idx < tabs.length - 1) {
            const next = tabs[idx + 1]
            setActiveTab(next.id)
            router.push(next.url)
        }
    }, [tabs, activeTabId, setActiveTab, router])

    useShortcut("nav.close-tab", "alt+w", "Закрыть вкладку", "navigation", handleCloseActiveTab)
    useShortcut("nav.prev-tab", "alt+arrowleft", "Предыдущая вкладка", "navigation", handlePrevTab)
    useShortcut("nav.next-tab", "alt+arrowright", "Следующая вкладка", "navigation", handleNextTab)

    const unread = unreadLabel(useNotificationStore((s) => s.unreadCount))

    return (
        <>
            <header className="relative flex h-12 shrink-0 items-center gap-1 border-b border-border bg-workspace-surface pr-2 md:pl-4">
                {/* Mobile only: on desktop the sidebar toggles from its edge (SidebarRail) */}
                <div className="flex h-full items-center pl-2 md:hidden">
                    {/* Notifications open from the user menu, which is behind this button on a phone. */}
                    <div className="relative">
                        <SidebarTrigger className="h-7 w-7 shrink-0 text-muted-foreground" aria-label={unread ? `Меню, ${unread}` : undefined} />
                        <UnreadBadge className="-right-1.5 -top-1 ring-workspace-surface" />
                    </div>
                    <div className="mx-2 h-4 w-px bg-border" />
                </div>

                {/* Scrollable tab bar */}
                <TabBar
                    onTabClick={handleTabClick}
                    onTabClose={handleTabClose}
                    onCloseOthers={handleCloseOthers}
                    onCloseRight={handleCloseRight}
                />

                {/* Tab overflow dropdown + Command Palette */}
                <TooltipProvider delayDuration={300}>
                    <div className="flex shrink-0 items-center justify-end gap-1 pl-2">
                        <TabOverflow onTabClick={handleTabClick} onCloseAll={handleCloseAll} />
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button
                                    id="command-palette-trigger"
                                    variant="secondary"
                                    size="sm"
                                    aria-label="Поиск и команды"
                                    className="gap-1.5 px-2 font-normal text-muted-foreground hover:text-foreground"
                                    onClick={() => useCommandPaletteStore.getState().setOpen(true)}
                                >
                                    {/* Phones only, where the shortcut is hidden: elsewhere it repeats the list's search icon. */}
                                    <Search className="sm:hidden" />
                                    <kbd className="pointer-events-none hidden select-none font-sans text-xs font-medium sm:inline">
                                        {formatCombo("mod+k")}
                                    </kbd>
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent side="bottom">Поиск и команды ({formatCombo("mod+k")})</TooltipContent>
                        </Tooltip>
                    </div>
                </TooltipProvider>
            </header>

            <NotificationPanel />

            {/* Dirty-state AlertDialog */}
            <AlertDialog
                open={!!pendingClose}
                onOpenChange={(open) => {
                    if (!open) setPendingClose(null)
                }}
            >
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{dialogText.title}</AlertDialogTitle>
                        <AlertDialogDescription>
                            {dialogText.body}
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel onClick={() => setPendingClose(null)}>
                            Отменить
                        </AlertDialogCancel>
                        <AlertDialogAction
                            onClick={handleConfirmClose}
                            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
                        >
                            Закрыть без сохранения
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </>
    )
}
