"use client"

import { SidebarInset, SidebarProvider } from "@/components/ui/sidebar"
import { useRecordVisit } from "@/hooks/useRecordVisit"
import { useShortcut } from "@/hooks/useShortcut"
import { resolveTitleFromUrl, tabIdForLocation } from "@/lib/tab-utils"
import { useOptionsStore } from "@/stores/useOptionsStore"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useTenantSettingsStore } from "@/stores/useTenantSettingsStore"
import { useTabsStore } from "@/stores/useTabsStore"
import { useTabStateStore } from "@/stores/useTabStateStore"
import { useUserPrefsStore } from "@/stores/useUserPrefsStore"
import dynamic from "next/dynamic"
import { usePathname, useSearchParams } from "next/navigation"
import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import { AppSidebar } from "./app-sidebar"
import { ImpersonationBanner } from "./impersonation-banner"
import { MFAEnrollmentBanner } from "./mfa-enrollment-banner"
import { ShortcutManager } from "./shortcut-manager"
import { SiteHeader } from "./site-header"

// Closed until summoned: they load beside the shell instead of delaying its first paint.
const CommandPalette = dynamic(() => import("./command-palette").then((m) => m.CommandPalette), { ssr: false })
const ShortcutHelpDialog = dynamic(() => import("./shortcut-help-dialog").then((m) => m.ShortcutHelpDialog), { ssr: false })

/**
 * RouteSync — ensures that if the user navigates via browser back/forward
 * or directly via URL, the tabs store stays in sync.
 */
function RouteSync() {
  const pathname = usePathname()
  const searchParams = useSearchParams()
  // AppShell restores the persisted tabs in its own effect, which React runs
  // after this child's. Opening a tab before that would persist the default
  // set over the saved tabs, so wait for the restore.
  const hydrated = useTabsStore((s) => s._hasHydrated)
  const metadataLoaded = useMetadataStore((s) => s.loaded)
  const search = searchParams.toString()
  const fullUrl = search ? `${pathname}?${search}` : pathname
  const tabId = tabIdForLocation(pathname, searchParams)
  useRecordVisit(tabId, fullUrl, hydrated)
  useEffect(() => {
    if (!hydrated) return
    const { tabs, openTab, setActiveTab, updateTabUrl } = useTabsStore.getState()
    const matchingTab = tabs.find((t) => t.id === tabId)
    if (matchingTab) {
      setActiveTab(matchingTab.id)
      // Keep tab URL in sync (e.g. ?copyFrom= added)
      if (matchingTab.url !== fullUrl) {
        updateTabUrl(matchingTab.id, fullUrl)
      }
    } else {
      // Auto-open a tab for this URL (e.g. browser back/forward)
      const result = openTab({
        id: tabId,
        title: resolveTitleFromUrl(pathname),
        url: fullUrl,
        provisional: true,
      })
      if (result.warning) toast.warning(result.warning)
    }
    // The page of a tab closed before this navigation is gone: its cache may go too.
    useTabStateStore.getState().clearLeftTabs(tabId, useTabsStore.getState().tabs.map((t) => t.id))
  }, [pathname, fullUrl, tabId, hydrated])

  // A closed tab opened again while its page is still on screen changes no
  // route; it starts anew instead of showing what was discarded.
  const tabs = useTabsStore((s) => s.tabs)
  useEffect(() => {
    useTabStateStore.getState().clearReopenedTabs(tabs.map((t) => t.id))
  }, [tabs])

  // A title read from the URL before metadata loaded can miss the entity's
  // name; resolve it again once metadata is in. This also heals tabs saved
  // with such a guess before tabs recorded it.
  useEffect(() => {
    if (hydrated && metadataLoaded) useTabsStore.getState().refreshProvisionalTitles(resolveTitleFromUrl)
  }, [hydrated, metadataLoaded])

  return null
}

export function AppShell({ children }: { children: React.ReactNode }) {
  const fetchMeta = useMetadataStore((s) => s.fetch)
  const fetchOptions = useOptionsStore((s) => s.fetch)
  const fetchTenantSettings = useTenantSettingsStore((s) => s.fetch)
  const reopened = useTabStateStore((s) => s.reopened)
  useEffect(() => {
    void fetchMeta()
    void fetchOptions()
    void fetchTenantSettings()
  }, [fetchMeta, fetchOptions, fetchTenantSettings])

  // Rehydrate persisted tabs (must happen client-side to avoid hydration mismatch)
  useEffect(() => { useTabsStore.persist.rehydrate() }, [])

  // The panel stays as the user left it, on every device they sign in from.
  const sidebarCollapsed = useUserPrefsStore((s) => s.interface.sidebarCollapsed ?? false)
  const setSidebarOpen = useCallback((open: boolean) => {
    useUserPrefsStore.getState().updateInterface({ sidebarCollapsed: !open })
  }, [])

  // ── Keyboard shortcuts: Help Dialog (Ctrl+/) ──────────────────────────
  const [helpOpen, setHelpOpen] = useState(false)
  const openHelp = useCallback(() => setHelpOpen(true), [])
  useShortcut("general.help", "mod+/", "Горячие клавиши", "general", openHelp)

  return (
    <SidebarProvider open={!sidebarCollapsed} onOpenChange={setSidebarOpen}>
      {/* First in tab order: keyboard users skip the sidebar and the tab bar. */}
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:left-3 focus:top-3 focus:z-[100] focus:rounded-md focus:bg-background focus:px-3 focus:py-2 focus:text-sm focus:font-medium focus:shadow-md focus:outline-none focus:ring-2 focus:ring-ring"
      >
        Перейти к содержимому
      </a>
      <ShortcutManager />
      <ShortcutHelpDialog open={helpOpen} onOpenChange={setHelpOpen} />
      <CommandPalette />
      <AppSidebar />
      <SidebarInset>
        <ImpersonationBanner />
        <MFAEnrollmentBanner />
        <RouteSync />
        <SiteHeader />
        {/* A layer of its own: what sticks inside a page never covers the menu over it. */}
        <div key={reopened} id="main-content" tabIndex={-1} className="isolate flex flex-1 flex-col min-h-0 overflow-hidden bg-workspace-surface outline-none">
          {children}
        </div>
      </SidebarInset>
    </SidebarProvider>
  )
}
