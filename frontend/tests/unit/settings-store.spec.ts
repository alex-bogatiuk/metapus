import { expect, test } from "@playwright/test"
import { transitionScope } from "@/lib/auth-scope"
import { hasUnsavedSettings, useSettingsStore } from "@/stores/useSettingsStore"
import { defaultSystemSettings } from "@/types/settings"

const store = useSettingsStore.getState
const unsaved = () => hasUnsavedSettings(store())
const server = { ...defaultSystemSettings(), version: 3 }
const nativeFetch = globalThis.fetch

test.beforeEach(async () => {
  transitionScope({ tenantId: "A", principalId: "user", sessionId: "session", userVersion: "1", policyVersion: "1" })
  globalThis.fetch = async () => Response.json(server)
  await store().fetchSettings()
})
test.afterEach(() => {
  globalThis.fetch = nativeFetch
  transitionScope(null)
})

test("an edit is unsaved until it is put back", () => {
  expect(unsaved()).toBe(false)
  store().updateSection("general", "timezone", "Asia/Shanghai")
  expect(unsaved()).toBe(true)
  store().updateSection("general", "timezone", "UTC")
  expect(unsaved()).toBe(false)
})

test("saving a section keeps the other section's edit, unsaved", async () => {
  store().updateSection("general", "timezone", "Asia/Shanghai")
  store().updateSection("performance", "batchConcurrency", 8)
  const general = { ...server, general: { timezone: "Asia/Shanghai" }, version: 4 }
  globalThis.fetch = async () => Response.json(general)
  await store().saveSection("general")
  expect(store().settings).toEqual({ ...general, performance: { batchConcurrency: 8 } })
  expect(unsaved()).toBe(true)

  globalThis.fetch = async (_, init) => {
    expect(JSON.parse(String(init?.body))).toEqual({ data: { batchConcurrency: 8 }, version: 4 })
    return Response.json({ ...general, performance: { batchConcurrency: 8 }, version: 5 })
  }
  await store().saveSection("performance")
  expect(unsaved()).toBe(false)
})

test("an edit made while saving, and a refused save, stay unsaved", async () => {
  const response = Promise.withResolvers<Response>()
  store().updateSection("general", "timezone", "Asia/Shanghai")
  globalThis.fetch = () => response.promise
  const saving = store().saveSection("general")
  store().updateSection("general", "timezone", "Europe/Berlin")
  response.resolve(Response.json({ ...server, general: { timezone: "Asia/Shanghai" }, version: 4 }))
  await saving
  expect(store().settings).toMatchObject({ general: { timezone: "Europe/Berlin" }, version: 4 })
  expect(unsaved()).toBe(true)

  globalThis.fetch = async () => Response.json({ code: "CONCURRENT_MODIFICATION", message: "conflict" }, { status: 409 })
  await store().saveSection("general")
  expect(store().settings.general.timezone).toBe("Europe/Berlin")
  expect(unsaved()).toBe(true)
})
