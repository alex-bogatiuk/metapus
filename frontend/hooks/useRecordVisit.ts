import { useEffect } from "react"
import { useRecentStore } from "@/stores/useRecentStore"
import { isPlaceholderTitle, useTabsStore } from "@/stores/useTabsStore"

/**
 * Puts the page on screen first among the recent ones, whichever way it was opened.
 * A record is listed once its name is known. A name still being typed into the form
 * is not the record's yet, so a changed form keeps the name it was listed with.
 *
 * @param tabId the tab of the address on screen
 * @param url the address with its query
 * @param ready false until the saved tabs are restored
 */
export function useRecordVisit(tabId: string, url: string, ready: boolean) {
  const tab = useTabsStore((s) => ready && s.activeTabId === tabId ? s.tabs.find((t) => t.id === tabId) : undefined)
  const isOpen = tab !== undefined
  const title = tab && !tab.isDirty && !isPlaceholderTitle(tab.title) ? tab.title : undefined

  useEffect(() => {
    if (isOpen) useRecentStore.getState().addRecent({ url, title })
  }, [isOpen, url, title])
}
