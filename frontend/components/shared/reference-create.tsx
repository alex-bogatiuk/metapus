"use client"

import { Plus } from "lucide-react"
import { useShallow } from "zustand/react/shallow"
import { Button } from "@/components/ui/button"
import { CommandItem } from "@/components/ui/command"
import { usePermissions } from "@/hooks/use-permissions"
import { entityRegistry } from "@/lib/entity-registry"
import { findHTTPContract } from "@/lib/http-contracts"
import { allowed, entityCreatePermission } from "@/lib/navigation-access"
import { entityOptionState, optionAllowsEntry } from "@/lib/option-access"
import { resolveEntityFromEndpoint } from "@/lib/reference-utils"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useOptionAccess } from "@/stores/useOptionsStore"

/**
 * Whether a picker may offer a new record of its catalog: the user has the
 * right to create one, its option is on, the server takes it, and its form is
 * the metadata form, which knows how to hand the record back.
 */
function useCanCreateReference(endpoint: string): boolean {
  const metadata = useMetadataStore(useShallow((state) => ({ byKey: state.byKey, byRoute: state.byRoute, loaded: state.loaded })))
  const options = useOptionAccess()
  const permissions = usePermissions()
  const resolved = resolveEntityFromEndpoint(endpoint)
  if (!resolved || resolved.entityType !== "catalog") return false
  const { entity } = resolved
  return optionAllowsEntry(entityOptionState(entity.key, metadata, options))
    && allowed(entityCreatePermission(entity), permissions.has)
    && !!findHTTPContract("api", "POST", endpoint)
    && !entityRegistry.getByRoute(entity.routePrefix ?? entity.key)?.formComponent
}

interface ReferenceCreateProps {
  endpoint: string
  /** The text of the picker's search. */
  search: string
  onCreate: (name: string) => void
}

function CreateLabel({ name }: { name: string }) {
  return (
    <>
      <Plus aria-hidden className="!size-3.5 shrink-0" />
      <span className="truncate">{name ? `Создать «${name}»` : "Создать"}</span>
    </>
  )
}

/**
 * The last line of a field's drop-down. While the search is still running it
 * cannot be chosen: Enter right after typing must not create a record that exists.
 */
export function ReferenceCreateItem({ endpoint, search, onCreate, ready }: ReferenceCreateProps & { ready: boolean }) {
  const name = search.trim()
  if (!useCanCreateReference(endpoint)) return null
  if (!ready) {
    return <div aria-hidden className="flex items-center gap-2 px-2 py-1.5 text-xs text-muted-foreground"><CreateLabel name={name} /></div>
  }
  return (
    <CommandItem value="__create" onSelect={() => onCreate(name)} className="cursor-pointer text-xs text-primary">
      <CreateLabel name={name} />
    </CommandItem>
  )
}

/** The same command in the full list («Показать все…»). */
export function ReferenceCreateButton({ endpoint, search, onCreate }: ReferenceCreateProps) {
  const name = search.trim()
  if (!useCanCreateReference(endpoint)) return null
  return (
    <Button type="button" variant="outline" size="sm" className="max-w-64" onClick={() => onCreate(name)}>
      <CreateLabel name={name} />
    </Button>
  )
}
