import { useCallback } from "react"
import { usePathname } from "next/navigation"
import useSWR from "swr"
import { toast } from "sonner"
import { ApiError } from "@/lib/api"
import { settingsGroupsApi, type SettingsGroup } from "@/lib/api/settings-groups"
import { getSessionGeneration, isCurrentSession } from "@/lib/auth-scope"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import { createTabStateKey, useTabStateStore } from "@/stores/useTabStateStore"
import { useTabsStore } from "@/stores/useTabsStore"

interface Edit {
  /** The version of the group these edits were started from. */
  version: number
  /** Only the edited fields. */
  values: JsonObject
  saving?: boolean
}

const editsKey = createTabStateKey<Record<string, Edit>>("settings.groups")
const NO_EDITS: Record<string, Edit> = {}

/** The groups of settings the configuration declares. */
export function useSettingsGroups() {
  return useSWR("settings-groups", settingsGroupsApi.list)
}

/**
 * The unsaved edits of one group, as a draft of the tab: they survive a
 * switch to another tab or section and go when the tab is closed.
 */
export function useSettingsGroupForm(group: SettingsGroup) {
  const tabId = usePathname()
  const generation = getSessionGeneration()
  const { mutate } = useSettingsGroups()
  const edit = useTabStateStore((store) => store.get(tabId, editsKey) ?? NO_EDITS)[group.key]

  const write = useCallback((change: (edit: Edit | undefined) => Edit | undefined) => {
    if (!isCurrentSession(generation)) return
    const store = useTabStateStore.getState()
    const { [group.key]: old, ...rest } = store.get(tabId, editsKey) ?? NO_EDITS
    const next = change(old)
    const edits = next ? { ...rest, [group.key]: next } : rest
    store.set(tabId, editsKey, edits)
    useTabsStore.getState().setTabDirty(tabId, Object.keys(edits).length > 0, "settingsGroups")
  }, [tabId, group.key, generation])

  const change = (name: string, value: JsonValue) => write((old) => {
    const values = { ...old?.values, [name]: value }
    // A value put back is no edit, unless it is of what is being saved.
    if (!old?.saving && value === group.values[name]) delete values[name]
    if (Object.keys(values).length === 0) return undefined
    return { version: group.version, ...old, values }
  })

  const save = async () => {
    if (!edit) return
    write(() => ({ ...edit, saving: true }))
    try {
      const updated = await settingsGroupsApi.update(group.key, { ...group.values, ...edit.values }, edit.version)
      if (!isCurrentSession(generation)) return
      await mutate((groups) => groups?.map((item) => (item.key === updated.key ? updated : item)), { revalidate: false })
      write((now) => {
        // What was typed while saving stays; a closed tab has no edits.
        const later = Object.entries(now?.values ?? {}).filter(([name, value]) => value !== updated.values[name])
        return later.length > 0 ? { version: updated.version, values: Object.fromEntries(later) } : undefined
      })
      toast.success("Настройки сохранены")
    } catch (error) {
      if (!isCurrentSession(generation)) return
      write((now) => now && { ...now, saving: false })
      if (error instanceof ApiError && error.status === 409) {
        toast.error("Настройки изменены другим пользователем")
        void mutate()
      } else {
        toast.error(error instanceof Error ? error.message : "Не удалось сохранить настройки. Проверьте соединение или попробуйте позже.")
      }
    }
  }

  return {
    values: { ...group.values, ...edit?.values },
    dirty: edit !== undefined,
    saving: edit?.saving ?? false,
    /** Someone else saved the group after these edits were started. */
    conflict: edit !== undefined && !edit.saving && edit.version !== group.version,
    change,
    save,
    discard: () => write(() => undefined),
  }
}
