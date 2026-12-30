import { create } from "zustand"
import { useShallow } from "zustand/react/shallow"
import { toast } from "sonner"
import { clearFieldMetadata } from "@/lib/api/meta"
import { apiFetch, ApiError } from "@/lib/api"
import { getSessionGeneration, isCurrentSession, registerScopedStore } from "@/lib/auth-scope"
import { useAuthStore } from "@/stores/useAuthStore"
import type { OptionListResponse, OptionResponse, UpdateOptionRequest } from "@/types/generated/http-contracts"

interface OptionsState {
  metadataRevision: number
  status: "idle" | "loading" | "loaded" | "error"
  options: OptionResponse[]
  byKey: ReadonlyMap<string, OptionResponse>
  error: string | null
  pendingKey: string | null
  fetch: () => Promise<void>
  setEnabled: (key: string, enabled: boolean) => Promise<boolean>
}

const loadError = "Не удалось загрузить функциональные опции."

export const useOptionsStore = create<OptionsState>()((set, get) => {
  const replaceOptions = (options: OptionListResponse) => {
    const { byKey, metadataRevision } = get()
    const changed = byKey.size > 0 && (options.length !== byKey.size ||
      options.some((option) => byKey.get(option.key)?.enabled !== option.enabled))
    if (changed) clearFieldMetadata()
    set({
      options,
      byKey: new Map(options.map((option) => [option.key, option])),
      status: "loaded",
      error: null,
      metadataRevision: changed ? metadataRevision + 1 : metadataRevision,
    })
  }

  const readOptions = async (generation: number) => {
    try {
      const options = await apiFetch<OptionListResponse>("/options")
      if (isCurrentSession(generation)) replaceOptions(options)
    } catch {
      if (isCurrentSession(generation)) set({ status: "error", error: loadError })
    }
  }

  return {
    status: "idle",
    metadataRevision: 0,
    options: [],
    byKey: new Map(),
    error: null,
    pendingKey: null,
    fetch: async () => {
      const { status, pendingKey } = get()
      if (status === "loaded" || status === "loading" || pendingKey !== null) return
      const generation = getSessionGeneration()
      set({ status: "loading", error: null })
      await readOptions(generation)
    },
    setEnabled: async (key, enabled) => {
      const { status, pendingKey } = get()
      if (status !== "loaded" || pendingKey !== null) return false
      const generation = getSessionGeneration()
      const scopeBefore = useAuthStore.getState().cacheScope
      const sameAuthorizedSession = () => {
        if (isCurrentSession(generation)) return true
        const current = useAuthStore.getState().cacheScope
        return Boolean(scopeBefore && current &&
          scopeBefore.tenantId === current.tenantId &&
          scopeBefore.principalId === current.principalId &&
          scopeBefore.userVersion === current.userVersion &&
          scopeBefore.policyVersion === current.policyVersion)
      }
      set({ pendingKey: key })
      try {
        const body: UpdateOptionRequest = { enabled }
        const options = await apiFetch<OptionListResponse>(`/options/${encodeURIComponent(key)}`, {
          method: "PUT",
          body: JSON.stringify(body),
        })
        if (!sameAuthorizedSession()) return false
        replaceOptions(options)
        return true
      } catch (error) {
        if (!sameAuthorizedSession()) return false
        toast.error(error instanceof ApiError
          ? error.parsedBody?.message ?? "Не удалось изменить функциональную опцию."
          : "Не удалось изменить функциональную опцию.")
        if (error instanceof ApiError && error.status === 422) await readOptions(getSessionGeneration())
        return false
      } finally {
        if (sameAuthorizedSession()) set({ pendingKey: null })
      }
    },
  }
})

registerScopedStore(useOptionsStore)

export type OptionAccessState = Pick<OptionsState, "status" | "byKey">

export function useOptionAccess(): OptionAccessState {
  return useOptionsStore(useShallow((state) => ({ status: state.status, byKey: state.byKey })))
}

export function useFieldMetadataRevision() {
  return useOptionsStore((state) => state.metadataRevision)
}
