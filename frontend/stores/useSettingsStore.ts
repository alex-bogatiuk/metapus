import { registerScopedStore, getSessionGeneration, isCurrentSession } from "@/lib/auth-scope"
import { create } from "zustand"
import { z } from "zod"
import type {
  SystemSettings,
} from "@/types/settings"
import { defaultSystemSettings } from "@/types/settings"
import { api } from "@/lib/api"
import { toast } from "sonner"
import { ApiError } from "@/lib/api"
import { settingsSectionSchemas, systemSettingsSchema, type SettingsSection, type SettingValue } from "@/lib/schemas/settings"


interface SettingsState {
  /** The settings on screen, with the edits not saved yet. */
  settings: SystemSettings
  /** The settings as the server last returned them. */
  saved: SystemSettings
  isLoading: boolean
  isSaving: boolean
  error: string | null

  /** Fetch settings from API. */
  fetchSettings: () => Promise<void>

  /** Save a specific section to API with optimistic locking. */
  saveSection: (section: SettingsSection) => Promise<void>

  /** Generic section updater for metadata-driven renderer. */
  updateSection: (section: SettingsSection, key: string, value: SettingValue) => void
}

export type { SettingsSection }

const sectionKeys = z.keyof(z.object(settingsSectionSchemas)).options
const initialSettings = defaultSystemSettings()

/** The sections whose values differ from the given ones. */
function changedSections(settings: SystemSettings, base: SystemSettings): SettingsSection[] {
  return sectionKeys.filter(s => JSON.stringify(settings[s]) !== JSON.stringify(base[s]))
}

export function hasUnsavedSettings(state: Pick<SettingsState, "settings" | "saved">): boolean {
  return changedSections(state.settings, state.saved).length > 0
}

export const useSettingsStore = create<SettingsState>((set, get) => ({
  settings: initialSettings,
  saved: initialSettings,
  isLoading: false,
  isSaving: false,
  error: null,

  fetchSettings: async () => {
    const generation = getSessionGeneration()
    set({ isLoading: true, error: null })
    try {
      const data = await api.settings.get()
      if (!isCurrentSession(generation)) return
      set({ settings: data, saved: data, isLoading: false })
    } catch (err) {
      if (!isCurrentSession(generation)) return
      const msg = err instanceof Error ? err.message : "Не удалось загрузить настройки. Проверьте соединение или обновите страницу."
      set({ error: msg, isLoading: false })
    }
  },

  saveSection: async (section: SettingsSection) => {
    const generation = getSessionGeneration()
    const state = get()
    set({ isSaving: true })
    try {
      const sectionData = state.settings[section]
      const updated = await api.settings.updateSection(
        section,
        sectionData,
        state.settings.version
      )
      if (!isCurrentSession(generation)) return
      // Edits of the other sections, and those made while saving, stay unsaved.
      const { settings, saved } = get()
      const kept = changedSections(settings, { ...saved, [section]: sectionData }).map(s => [s, settings[s]])
      set({
        settings: systemSettingsSchema.parse({ ...updated, ...Object.fromEntries(kept) }),
        saved: updated,
        isSaving: false,
      })
      toast.success("Настройки сохранены")
    } catch (err) {
      if (!isCurrentSession(generation)) return
      set({ isSaving: false })
      if (err instanceof ApiError && err.status === 409) {
        toast.error("Настройки изменены другим пользователем. Обновите страницу.")
      } else {
        const msg = err instanceof Error ? err.message : "Не удалось сохранить настройки. Проверьте соединение или попробуйте позже."
        toast.error(msg)
      }
    }
  },

  updateSection: (section, key, value) =>
    set((state) => ({
      settings: systemSettingsSchema.parse({
        ...state.settings,
        [section]: {
          ...state.settings[section],
          [key]: value,
        },
      }),
    })),
}))

registerScopedStore(useSettingsStore)
