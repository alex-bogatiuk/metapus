import { useMemo } from "react"
import useSWR from "swr"
import { Workflow } from "lucide-react"
import { processingsApi } from "@/lib/api/processings"
import { getNavigation, type CommandNavItem } from "@/lib/navigation"
import { PROCESSING_INDEX, withProcessings } from "@/lib/navigation-areas"
import { optionAllowsEntry, optionState } from "@/lib/option-access"
import { useOptionAccess } from "@/stores/useOptionsStore"

// The server filters both the native administrative tools and configuration
// commands. The sidebar, palette and list share the session's SWR cache and
// hide processings whose functional option is disabled.
export function useProcessings() {
    const swr = useSWR("/processings", processingsApi.list)
    const options = useOptionAccess()
    const data = useMemo(
        () => swr.data?.filter((item) => optionAllowsEntry(optionState(item.option, options))),
        [swr.data, options],
    )
    return { ...swr, data }
}

/** The menu's sections with the user's processings in them, and the palette's entries for those. */
export function useProcessingNavigation() {
    const { data, error } = useProcessings()
    return useMemo(() => {
        const items = error || !data ? [] : data
        const commands = (items.length > 0 ? [PROCESSING_INDEX, ...items] : []).map<CommandNavItem>(item => ({
            id: item.url, label: item.label, url: item.url, section: "navigate", icon: Workflow,
            keywords: `обработки ${item.subsystem} ${item.description}`.toLowerCase(),
            ...(item.option ? { option: item.option } : {}),
        }))
        return { sections: withProcessings(getNavigation(), items), commands }
    }, [data, error])
}
