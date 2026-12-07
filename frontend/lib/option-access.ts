import { allowed, entityEntryRoute } from "@/lib/navigation-access"
import type { useMetadataStore } from "@/stores/useMetadataStore"
import type { OptionAccessState } from "@/stores/useOptionsStore"
import type { MetadataCreateBasedOnDef } from "@/types/generated/http-contracts"

type Metadata = Pick<ReturnType<typeof useMetadataStore.getState>, "byKey" | "byRoute" | "loaded">

type EntityOptionState = "free" | "metadata-pending" | "options-pending" | "options-error" | "enabled" | "disabled"

function optionState(key: string | undefined, options: OptionAccessState): EntityOptionState {
  if (!key) return "free"
  if (options.status === "error") return "options-error"
  if (options.status !== "loaded") return "options-pending"
  return options.byKey.get(key)?.enabled ? "enabled" : "disabled"
}

export function entityOptionState(entityKeyOrRoute: string, metadata: Metadata, options: OptionAccessState): EntityOptionState {
  if (!metadata.loaded) return "metadata-pending"
  const entity = metadata.byKey[entityKeyOrRoute] ?? metadata.byRoute[entityKeyOrRoute]
  return optionState(entity?.option, options)
}

export function optionAllowsEntry(state: EntityOptionState): boolean {
  return state === "free" || state === "enabled"
}

export function withEntityOptions<T extends { url: string }>(items: T[], metadata: Metadata, options: OptionAccessState): T[] {
  return items.filter(({ url }) => {
    const entry = entityEntryRoute(url)
    return !entry || optionAllowsEntry(entityOptionState(entry, metadata, options))
  })
}

export function availableBasisTargets(targets: MetadataCreateBasedOnDef[] | undefined, options: OptionAccessState, has: (code: string) => boolean): MetadataCreateBasedOnDef[] {
  return (targets ?? []).filter((target) =>
    allowed(target.permission, has) && optionAllowsEntry(optionState(target.option, options)),
  )
}
