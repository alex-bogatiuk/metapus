import { useCallback } from "react"
import { useShallow } from "zustand/react/shallow"
import { usePermissions } from "@/hooks/use-permissions"
import { allowed, withEntityPermissions } from "@/lib/navigation-access"
import { withEntityOptions } from "@/lib/option-access"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useOptionAccess } from "@/stores/useOptionsStore"

/** Leaves out the saved links to lists the user may no longer open; record links stay. */
export function useAccessibleLinks() {
  const metadata = useMetadataStore(useShallow((state) => ({ entities: state.entities, byKey: state.byKey, byRoute: state.byRoute, loaded: state.loaded })))
  const options = useOptionAccess()
  const permissions = usePermissions()
  return useCallback(<T extends { url: string }>(items: T[]) => withEntityOptions(
    withEntityPermissions(items, metadata.entities).filter((item) => allowed(item.permission, permissions.has)),
    metadata,
    options,
  ), [metadata, options, permissions])
}
