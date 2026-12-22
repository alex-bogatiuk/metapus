import { useCallback, useEffect, useState } from "react"
import { usePathname } from "next/navigation"
import { toast } from "sonner"
import { AUTO_FORM_STATE_KEY, useAutoFormDraft } from "@/hooks/useAutoFormDraft"
import { useTabState } from "@/hooks/useTabState"
import { api, ApiError } from "@/lib/api"
import { getSessionGeneration, isCurrentSession } from "@/lib/auth-scope"
import { fieldSaveTicket } from "@/lib/form-draft"
import { jsonObjectSnapshot, type JsonObject } from "@/lib/json-value"
import { systemSettingsSchema, type SettingsSection, type SettingValue } from "@/lib/schemas/settings"
import { createTabStateKey, useTabStateStore } from "@/stores/useTabStateStore"

const savingKey = createTabStateKey<boolean>("settings.saving")

/** Whether the tab holds edits of the system settings that are not saved. */
export function hasSettingsDraft(tabId: string): boolean {
  return useTabStateStore.getState().get(tabId, AUTO_FORM_STATE_KEY)?.dirty ?? false
}

/**
 * The system settings as one draft of the tab. Edits of every section survive
 * a switch to another tab and go when the tab is closed. Sections are saved
 * one by one; the others keep their edits.
 */
export function useSettingsForm() {
  const tabId = usePathname()
  const generation = getSessionGeneration()
  const { state, edit, startRead, finishRead, finishSave, current } = useAutoFormDraft(tabId, true)
  const [saving, setSaving] = useTabState(savingKey, false)
  const [loadError, setLoadError] = useState<string | null>(null)

  const load = useCallback(async (discard = false, signal?: AbortSignal) => {
    const ticket = startRead()
    try {
      const settings = await api.settings.get()
      if (signal?.aborted || !isCurrentSession(generation)) return
      finishRead(jsonObjectSnapshot(settings), ticket, discard)
      setLoadError(null)
    } catch (err) {
      if (signal?.aborted || !isCurrentSession(generation)) return
      setLoadError(err instanceof Error ? err.message : "Не удалось загрузить настройки. Проверьте соединение.")
    }
  }, [startRead, finishRead, generation])

  useEffect(() => {
    const controller = new AbortController()
    void load(false, controller.signal)
    // A closed tab is cleared on a timer, maybe before its page leaves the screen.
    const unsubscribe = useTabStateStore.subscribe((store) => {
      if (isCurrentSession(generation) && !store.get(tabId, AUTO_FORM_STATE_KEY)) void load(false, controller.signal)
    })
    return () => {
      unsubscribe()
      controller.abort()
    }
  }, [load, generation, tabId])

  const sectionValues = (section: SettingsSection): JsonObject => {
    const values = state.draft[section]
    return values && typeof values === "object" && !Array.isArray(values) ? values : {}
  }

  const change = (section: SettingsSection, key: string, value: SettingValue) =>
    edit(section, { ...sectionValues(section), [key]: value })

  const save = async (section: SettingsSection) => {
    const sent = current()
    const parsed = systemSettingsSchema.safeParse({ ...sent.serverSnapshot, [section]: sent.draft[section] })
    if (!parsed.success || sent.baseVersion === null) {
      toast.error("Проверьте введённые значения.")
      return
    }
    setSaving(true)
    try {
      const updated = await api.settings.updateSection(section, parsed.data[section], sent.baseVersion)
      if (!isCurrentSession(generation)) return
      // The tab may have been closed meanwhile, and even opened again with a new draft.
      if (current().revision >= sent.revision && current().serverSnapshot) {
        finishSave(jsonObjectSnapshot(updated), fieldSaveTicket(sent, section))
      } else if (current().serverSnapshot) {
        void load()
      }
      toast.success("Настройки сохранены")
    } catch (err) {
      if (!isCurrentSession(generation)) return
      if (err instanceof ApiError && err.status === 409) {
        toast.error("Настройки изменены другим пользователем")
        if (current().serverSnapshot) void load()
      } else {
        toast.error(err instanceof Error ? err.message : "Не удалось сохранить настройки. Проверьте соединение или попробуйте позже.")
      }
    } finally {
      if (isCurrentSession(generation) && current().serverSnapshot) setSaving(false)
    }
  }

  return { loaded: state.serverSnapshot !== null, conflict: state.conflict, loadError, saving, sectionValues, change, save, load }
}
