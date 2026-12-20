import { useMemo } from "react"
import useSWR from "swr"
import { Workflow } from "lucide-react"
import { processingsApi } from "@/lib/api/processings"
import type { CommandNavItem, NavSection } from "@/lib/navigation"
import type { ProcessingSummary } from "@/types/generated/http-contracts"

export function groupProcessings(items: ProcessingSummary[]) {
    const groups = new Map<string, ProcessingSummary[]>()
    for (const item of items) {
        const group = groups.get(item.subsystem) ?? []
        group.push(item)
        groups.set(item.subsystem, group)
    }
    return Array.from(groups)
}

// The server filters both the native administrative tools and configuration
// commands. The sidebar, palette and list share the session's SWR cache.
export function useProcessings() {
    return useSWR("/processings", processingsApi.list)
}

export function useProcessingNavigation() {
    const { data, error } = useProcessings()
    return useMemo(() => {
        if (error || !data?.length) return { sections: [], commands: [] }
        const index = { key: "all", label: "Все обработки", url: "/processings", subsystem: "", description: "" }
        const sections: NavSection[] = [{
            title: "Обработки", icon: Workflow,
            groups: [
                { label: "Обзор", items: [{ entityKey: "processings", fallback: index.label, url: index.url }] },
                ...groupProcessings(data).map(([label, items]) => ({
                    label,
                    items: items.map(item => ({
                        entityKey: `processing:${item.key}`, fallback: item.label, url: item.url, description: item.description,
                    })),
                })),
            ],
        }]
        const commands = [index, ...data].map<CommandNavItem>(item => ({
            id: item.url, label: item.label, url: item.url, section: "navigate", icon: Workflow,
            keywords: `обработки ${item.subsystem} ${item.description}`.toLowerCase(),
        }))
        return { sections, commands }
    }, [data, error])
}
