"use client"

import { useShallow } from "zustand/react/shallow"
import Link from "next/link"
import type { ReactNode } from "react"
import { LoadError, MetadataLoadError } from "@/components/shared/load-error"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { usePermissions } from "@/hooks/use-permissions"
import { entityOptionState, optionAllowsEntry } from "@/lib/option-access"
import { SYSTEM_ADMIN } from "@/lib/system-permissions"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useOptionAccess, useOptionsStore } from "@/stores/useOptionsStore"

export const functionalOptionsSection = "functional-options"

export function OptionsLoadError() {
  const error = useOptionsStore((s) => s.error)
  const fetchOptions = useOptionsStore((s) => s.fetch)
  return <LoadError message={error} retry={fetchOptions} />
}

export function OptionCreateGate({ entity, children }: { entity: string; children: ReactNode }) {
  const metadata = useMetadataStore(useShallow((state) => ({ byKey: state.byKey, byRoute: state.byRoute, loaded: state.loaded })))
  const metadataFailed = useMetadataStore((s) => s.loadFailed)
  const options = useOptionAccess()
  const permissions = usePermissions()
  const state = entityOptionState(entity, metadata, options)
  if (optionAllowsEntry(state)) return children

  if (metadataFailed) return <MetadataLoadError />

  if (state === "options-error") return <div className="p-4"><OptionsLoadError /></div>

  if (state === "disabled") {
    const meta = metadata.byKey[entity] ?? metadata.byRoute[entity]
    const key = meta?.option ?? ""
    const label = options.byKey.get(key)?.label ?? key
    return (
      <div className="p-4">
        <Alert>
          <AlertDescription>
            <p>Опция «{label}» выключена. Включите её в настройках, чтобы создавать «{meta?.presentation.singular}».</p>
            {permissions.has(SYSTEM_ADMIN) && (
              <Button variant="link" size="sm" asChild>
                <Link href={`/settings?section=${functionalOptionsSection}`}>Функциональные опции</Link>
              </Button>
            )}
          </AlertDescription>
        </Alert>
      </div>
    )
  }

  return (
    <div role="status" aria-label="Загрузка формы" className="flex flex-col gap-3 p-4">
      <Skeleton className="h-8 w-64 max-w-full" />
      <Skeleton className="h-24 w-full max-w-xl" />
    </div>
  )
}
