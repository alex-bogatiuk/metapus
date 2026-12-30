import { useEffect } from "react"
import { useTenantSettingsStore } from "@/stores/useTenantSettingsStore"

/** The tenant's IANA timezone for any authenticated user, undefined until it is read. */
export function useTenantTimezone(): string | undefined {
  const status = useTenantSettingsStore((s) => s.status)
  const timezone = useTenantSettingsStore((s) => s.timezone)
  const fetch = useTenantSettingsStore((s) => s.fetch)

  useEffect(() => {
    if (status === "idle") {
      void fetch()
    }
  }, [status, fetch])

  return timezone
}
