import { create } from "zustand"
import { apiFetch } from "@/lib/api/core"
import { getSessionGeneration, isCurrentSession, registerScopedStore } from "@/lib/auth-scope"
import { settingsSectionSchemas } from "@/lib/schemas/settings"
import { validTimezone } from "@/lib/timezones"
import type { SystemSettings } from "@/types/settings"

interface TenantSettingsState {
  status: "idle" | "loading" | "loaded" | "error"
  timezone: string | undefined
  fetch: () => Promise<void>
  setTimezone: (timezone: string) => void
}

export const useTenantSettingsStore = create<TenantSettingsState>()((set, get) => ({
  status: "idle",
  timezone: undefined,
  fetch: async () => {
    const { status } = get()
    if (status === "loaded" || status === "loading") return
    const generation = getSessionGeneration()
    set({ status: "loading" })
    try {
      const raw = await apiFetch<SystemSettings["general"]>("/settings/general")
      if (!isCurrentSession(generation)) return
      const parsed = settingsSectionSchemas.general.parse(raw)
      set({
        timezone: validTimezone(parsed.timezone) ? parsed.timezone : "UTC",
        status: "loaded",
      })
    } catch {
      if (!isCurrentSession(generation)) return
      set({ status: "error" })
    }
  },
  setTimezone: (timezone) => {
    if (validTimezone(timezone)) {
      set({ timezone, status: "loaded" })
    }
  },
}))

registerScopedStore(useTenantSettingsStore)
