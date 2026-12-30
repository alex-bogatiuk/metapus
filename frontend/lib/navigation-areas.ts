/**
 * What the sidebar shows of the navigation: the processings the server lists,
 * put where the configuration wants them, and no section that would only
 * repeat others.
 */
import { Workflow } from "lucide-react"
import type { Navigation, NavSection, NavSectionItem } from "@/lib/navigation"
import type { ProcessingSummary } from "@/types/generated/http-contracts"

export const PROCESSING_INDEX: Pick<ProcessingSummary, "key" | "label" | "url" | "subsystem" | "description" | "option"> = { key: "all", label: "Все обработки", url: "/processings", subsystem: "", description: "" }
const _prefix = "processing:"
const _index: NavSectionItem = { entityKey: "processings", fallback: PROCESSING_INDEX.label, url: PROCESSING_INDEX.url }

export function groupProcessings(items: ProcessingSummary[]) {
  const groups = new Map<string, ProcessingSummary[]>()
  for (const item of items) {
    const group = groups.get(item.subsystem) ?? []
    group.push(item)
    groups.set(item.subsystem, group)
  }
  return Array.from(groups)
}

/**
 * The sections with the processings the user may run. One a section lists by
 * `processing:<key>` is shown there. The others go to the navigation's place
 * for them, or to a section of their own, both starting with the page of all.
 */
export function withProcessings(navigation: Navigation, processings: ProcessingSummary[]): NavSection[] {
  const byKey = new Map(processings.map((item) => [_prefix + item.key, item]))
  const listed = new Set<string>()
  const sections = navigation.sections.map((section) => ({
    ...section,
    groups: section.groups.map((group) => ({
      ...group,
      items: group.items.flatMap((item) => {
        if (!item.entityKey.startsWith(_prefix)) return [item]
        const processing = byKey.get(item.entityKey)
        listed.add(item.entityKey)
        return processing ? [{ ...item, fallback: processing.label, url: processing.url, option: item.option ?? processing.option }] : []
      }),
    })),
  }))
  const rest = processings.filter((item) => !listed.has(_prefix + item.key))
  if (rest.length === 0) return sections

  const { processings: place } = navigation
  const group = place && sections.find((s) => s.title === place.section)?.groups.find((g) => g.label === place.group)
  if (group) {
    group.items.push(_index, ...rest.map((item) => ({ entityKey: _prefix + item.key, fallback: item.label, url: item.url, option: item.option })))
    return sections
  }
  return [...sections, {
    title: "Обработки", icon: Workflow,
    groups: [
      { label: "Обзор", items: [_index] },
      ...groupProcessings(rest).map(([label, items]) => ({
        label,
        items: items.map((item) => ({ entityKey: _prefix + item.key, fallback: item.label, url: item.url, description: item.description, option: item.option })),
      })),
    ],
  }]
}

interface PlacedSection {
  groups: { items: { url: string }[] }[]
}

const urlsOf = (section: PlacedSection) => section.groups.flatMap((group) => group.items.map((item) => item.url))

/**
 * Leaves out a section whose every page is in the others, as sales with
 * nothing but the common catalogs for a cashier. The first of equal ones stays,
 * so no page is lost.
 */
export function withoutRepeatedSections<T extends PlacedSection>(sections: T[]): T[] {
  let kept = sections
  for (const section of [...sections].reverse()) {
    const others = kept.filter((s) => s !== section)
    const elsewhere = new Set(others.flatMap(urlsOf))
    if (urlsOf(section).every((url) => elsewhere.has(url))) kept = others
  }
  return kept
}
