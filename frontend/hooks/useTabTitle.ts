import { useEffect } from "react"
import { usePathname } from "next/navigation"
import { newRecordTitle } from "@/lib/tab-utils"
import { useTabsStore } from "@/stores/useTabsStore"

/**
 * Updates the tab title for the current page.
 * Call with the entity name after data is loaded.
 *
 * @param entityName — display name of the entity (e.g. "Tether USD")
 * @param metadataType — human-readable type label (e.g. "Токен")
 * @param mark — what an unsaved record is (see newRecordMark); shown until the form navigates to the saved one
 * @returns The resolved title, also usable in the form toolbar.
 */
export function useTabTitle(entityName: string | undefined, metadataType: string, mark?: string, tabId?: string) {
    const pathname = usePathname()
    const key = tabId ?? pathname
    const updateTabTitle = useTabsStore((s) => s.updateTabTitle)
    const currentTitle = useTabsStore((s) => s.tabs.find((tab) => tab.id === key)?.title)
    const title = mark
        ? newRecordTitle(metadataType, mark, entityName)
        : entityName ? `${entityName} (${metadataType})` : undefined

    useEffect(() => {
        if (!title || currentTitle === undefined || currentTitle === title) return
        updateTabTitle(key, title)
    }, [title, currentTitle, key, updateTabTitle])

    return title
}
