import { expect, test } from "@playwright/test"
import { mergeListColumns } from "@/lib/metadata-columns"
import { transitionScope } from "@/lib/auth-scope"
import { useOptionsStore } from "@/stores/useOptionsStore"
import type { OptionResponse } from "@/types/generated/http-contracts"

const store = useOptionsStore.getState
const fleet: OptionResponse = {
  key: "fleet", label: "Автопарк", layer: "base", enabled: false, enabledByDefault: false, dependsOn: [],
}
const addon: OptionResponse = {
  ...fleet, key: "service", label: "Сервис", layer: "addon", dependsOn: [fleet.key],
}
const nativeFetch = globalThis.fetch

function scope(tenantId: string) {
  return { tenantId, principalId: "user", sessionId: "session", userVersion: "1", policyVersion: "1" }
}

test.beforeEach(() => transitionScope(scope("A")))
test.afterEach(() => {
  globalThis.fetch = nativeFetch
  transitionScope(null)
})

test("a single PUT is pending and replaces the full list and index from the response", async () => {
  const requests: string[] = []
  const put = Promise.withResolvers<Response>()
  globalThis.fetch = async (input, init) => {
    requests.push(String(input).split("/api/v1").at(-1) ?? "")
    if (init?.method !== "PUT") return Response.json([fleet])
    expect(JSON.parse(String(init.body))).toEqual({ enabled: true })
    return put.promise
  }
  await store().fetch()
  const pending = store().setEnabled(fleet.key, true)
  expect(store().pendingKey).toBe(fleet.key)
  expect(store().options).toEqual([fleet])
  expect(await store().setEnabled(addon.key, true)).toBe(false)
  expect(requests).toEqual(["/options", "/options/fleet"])
  const enabled = { ...addon, enabled: true }
  put.resolve(Response.json([enabled]))
  expect(await pending).toBe(true)
  expect(store().options).toEqual([enabled])
  expect([...store().byKey]).toEqual([[addon.key, enabled]])
  expect(store().pendingKey).toBeNull()
})

test("a failed PUT keeps the list and 422 reconciles it with a new GET while locked", async () => {
  const enabled = { ...fleet, enabled: true }
  const reconciliation = Promise.withResolvers<Response>()
  const started = Promise.withResolvers<void>()
  let status = 500
  let gets = 0
  globalThis.fetch = async (_input, init) => {
    if (init?.method === "PUT") return Response.json({ message: "Текущее состояние изменилось" }, { status })
    gets++
    if (gets === 1) return Response.json([fleet])
    started.resolve()
    return reconciliation.promise
  }
  await store().fetch()
  expect(await store().setEnabled(fleet.key, true)).toBe(false)
  expect(store().options).toEqual([fleet])
  expect(gets).toBe(1)
  expect(store().pendingKey).toBeNull()
  status = 422
  const pending = store().setEnabled(fleet.key, true)
  await started.promise
  expect(store().options).toEqual([fleet])
  expect(store().pendingKey).toBe(fleet.key)
  reconciliation.resolve(Response.json([enabled]))
  expect(await pending).toBe(false)
  expect(gets).toBe(2)
  expect(store().options).toEqual([enabled])
  expect(store().pendingKey).toBeNull()
})

test("fetch retries after error and an empty response is loaded", async () => {
  let calls = 0
  globalThis.fetch = async () => ++calls === 1 ? Response.json({}, { status: 500 }) : Response.json([])
  await store().fetch()
  expect(store().status).toBe("error")
  expect(store().error).toBeTruthy()
  await store().fetch()
  expect(store().status).toBe("loaded")
  expect(store().error).toBeNull()
  expect(store().options).toEqual([])
  expect(calls).toBe(2)
})

test("responses from tenant A leave tenant B's list and pending PUT intact", async () => {
  const fromA = Promise.withResolvers<Response>()
  const fromB = Promise.withResolvers<Response>()
  globalThis.fetch = async (_input, init) => init?.method === "PUT" ? fromA.promise : Response.json([fleet])
  await store().fetch()
  const first = store().setEnabled(fleet.key, true)

  transitionScope(scope("B"))
  expect(store().status).toBe("idle")
  expect(store().pendingKey).toBeNull()
  globalThis.fetch = async (_input, init) => init?.method === "PUT" ? fromB.promise : Response.json([addon])
  await store().fetch()
  const second = store().setEnabled(addon.key, true)
  fromA.resolve(Response.json([{ ...fleet, enabled: true }]))
  expect(await first).toBe(false)
  expect(store().options).toEqual([addon])
  expect(store().pendingKey).toBe(addon.key)
  const enabled = { ...addon, enabled: true }
  fromB.resolve(Response.json([enabled]))
  expect(await second).toBe(true)
  expect(store().options).toEqual([enabled])
  expect(store().pendingKey).toBeNull()
})

test("an option change invalidates both metadata caches, including reads still in flight", async () => {
  const { metaApi, getCachedMetaEntity, getCachedMetaFilters, readCachedMetaEntity, readCachedMetaFilters } = await import("@/lib/api/meta")
  const old = Promise.withResolvers<Response>()
  const data = { key: "vehicle", name: "Vehicle", type: "catalog", presentation: { singular: "Car", plural: "Cars" } }
  let changed = false
  globalThis.fetch = async (input, init) => {
    const path = String(input).split("/api/v1").at(-1)
    if (init?.method === "PUT") changed = true
    if (path === "/meta/entities") return Response.json([data])
    if (path?.startsWith("/options")) return Response.json([{ ...fleet, enabled: changed }])
    if (path?.endsWith("/filters")) return Response.json([])
    return changed ? Response.json({ ...data, fields: [{ name: "plate", type: "string" }] }) : old.promise
  }
  await store().fetch()
  await metaApi.listEntities()
  const pending = getCachedMetaEntity("Vehicle")
  expect(getCachedMetaEntity("vehicle")).toBe(pending)
  const filters = getCachedMetaFilters("vehicle")
  expect(getCachedMetaFilters("Vehicle")).toBe(filters)
  await filters
  expect(readCachedMetaFilters("Vehicle")).toEqual([])
  expect(await store().setEnabled(fleet.key, true)).toBe(true)
  expect(readCachedMetaFilters("Vehicle")).toBeUndefined()
  await getCachedMetaEntity("Vehicle")
  old.resolve(Response.json({ ...data, fields: [] }))
  await pending
  expect(readCachedMetaEntity("vehicle")?.fields.map(({ name }) => name)).toEqual(["plate"])
  transitionScope(scope("B"))
  expect(readCachedMetaEntity("Vehicle")).toBeUndefined()
  expect(readCachedMetaEntity("vehicle")).toBeUndefined()
})

test("list overlays cannot restore disabled scalar, reference or typed reference columns", () => {
  const columns = mergeListColumns({
    entityName: "receipt", fields: [{ name: "name", type: "string" }],
    disabledFields: ["lot", "warehouseId", "basis"],
    overlay: ["lot", "warehouse", "warehouseName", "basisDisplay", "other"].map(key => ({ key, label: key })),
  })
  expect(columns.map(column => column.key)).toEqual(["other", "name"])
})
