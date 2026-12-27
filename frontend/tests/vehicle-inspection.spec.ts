import { expect, test, type Page } from "@playwright/test"
import type { CreateVehicleInspectionRequest, VehicleInspectionResponse } from "@/configuration/automotive/types/generated/http-contracts"
import type { EntityMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const meta: EntityMetadataResponse = {
  key: "vehicle_inspection", name: "VehicleInspection", type: "document", routePrefix: "vehicle-inspection", option: "auto_service",
  presentation: { singular: "Акт осмотра автомобиля", plural: "Акты осмотра" },
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
    post: true, unpost: true, repost: false, copy: true, batchAction: false, batchActionByFilter: false,
    exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
  fields: [
    { name: "number", type: "string", label: "Номер" },
    { name: "date", type: "datetime", label: "Дата" },
    { name: "clientName", type: "string", label: "Клиент" },
    { name: "mileage", type: "integer", label: "Пробег (км)" },
  ],
  tableParts: [
    { name: "damages", label: "Повреждения", columns: [
      { name: "zone", type: "enum", label: "Место", enumValues: [{ value: "roof", label: "Крыша" }, { value: "front_left_door", label: "Левая передняя дверь" }] },
      { name: "kind", type: "enum", label: "Вид", enumValues: [{ value: "scratch", label: "Царапина" }, { value: "dent", label: "Вмятина" }] },
      { name: "description", type: "string", label: "Описание" },
    ] },
    { name: "findings", label: "Выявленные работы", columns: [{ name: "description", type: "string", label: "Описание" }] },
  ],
}
const act: VehicleInspectionResponse = {
  id: ids.adjustment, number: "АО-1", date: "2026-12-02T09:00:00Z", version: 2, posted: false, postedVersion: 0, deletionMark: false,
  basis: null, clientName: "Иван", mileage: 45210, fuelLevel: "half", revision: 0,
  damages: [{ lineId: ids.wallet, lineNo: 1, zone: "roof", kind: "scratch", description: "" }], findings: [],
}
const list = "/documents/vehicle-inspections"
const user = { ...erpUser, isAdmin: true }

async function setup(page: Page, stored: VehicleInspectionResponse = act, enabled = true) {
  await installSession(page, user)
  const writes: CreateVehicleInspectionRequest[] = []
  const previews: object[] = []
  await page.route("**/api/v1/**", route => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/options") return json(route, [
      { key: "work_orders", label: "Заказ-наряды", enabled: true, enabledByDefault: false, layer: "base", dependsOn: [] },
      { key: "auto_service", label: "Автосервис", enabled, enabledByDefault: false, layer: "addon", dependsOn: ["work_orders"] },
    ])
    if (path === "/meta/entities") {
      const { fields: _fields, ...summary } = meta
      return json(route, [{ ...summary, readPermission: "document:vehicle_inspection:read" }])
    }
    if (path === "/meta/" + meta.key || path === "/meta/" + meta.name) return json(route, meta)
    if (path === "/document/vehicle-inspection/" + act.id) {
      if (req.method() === "PUT") writes.push(req.postDataJSON())
      return json(route, stored)
    }
    if (path === "/processings/inspection_revisions/commands/list/preview") return json(route, { message: "Редакции", data: { rows: [
      { revision: 2, code: "9F31AA07", signedAt: "2026-12-02T12:00:00Z", signedBy: "Мария Котова", files: 3 },
      { revision: 1, code: "1C0E77B2", signedAt: "2026-12-02T10:00:00Z", signedBy: "Мария Котова", files: 1 },
    ] } })
    if (path === "/processings/inspection_revisions/commands/print/preview") {
      previews.push(req.postDataJSON())
      return json(route, { message: "Акт № АО-1, редакция 1", page: "<!doctype html><p>Редакция 1</p>" })
    }
    return json(route, commonAPIResponse(pathname, user) ?? [])
  })
  return { writes, previews }
}

test("a damage is marked on the scheme with the keyboard or the mouse", async ({ page }) => {
  const { writes } = await setup(page)
  await page.goto(`${list}/${act.id}`)
  const scheme = page.getByRole("region", { name: "Схема повреждений" })
  await expect(scheme.getByRole("button", { name: "Крыша, повреждения: 1" })).toBeVisible()
  await scheme.getByRole("button", { name: "Левая передняя дверь", exact: true }).click()
  await scheme.getByRole("button", { name: "Вмятина" }).click()
  await expect(scheme.getByRole("button", { name: "Левая передняя дверь, повреждения: 2" })).toBeVisible()
  await scheme.getByRole("button", { name: "Крыша, повреждения: 1" }).press("Enter")
  await scheme.getByRole("button", { name: "Царапина" }).press("Enter")
  await expect(scheme.getByRole("button", { name: "Крыша, повреждения: 1, 3" })).toBeVisible()
  await expect(page.locator('td[data-field="damages.1.zone"]')).toHaveText("Левая передняя дверь")
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].damages).toMatchObject([{ zone: "roof", kind: "scratch" }, { zone: "front_left_door", kind: "dent" }, { zone: "roof", kind: "scratch" }])
})

test("a signed act is read-only and prints an earlier revision", async ({ page }) => {
  const { previews } = await setup(page, { ...act, posted: true, revision: 2 })
  await page.goto(`${list}/${act.id}`)
  await expect(page.getByText("Подписана редакция 2. Её файлы удалить нельзя.")).toBeVisible()
  const scheme = page.getByRole("region", { name: "Схема повреждений" })
  await expect(scheme.getByRole("img", { name: "Крыша, повреждения: 1" })).toBeVisible()
  await expect(scheme.getByRole("button")).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Отменить проведение" })).toBeEnabled()
  await page.getByRole("button", { name: "Подписанные редакции" }).click()
  await expect(page.getByRole("dialog").getByRole("row", { name: /1C0E77B2/ })).toBeVisible()
  await page.getByRole("button", { name: "Печать редакции 1" }).click()
  await expect.poll(() => previews).toEqual([{ inspectionId: act.id, revision: 1 }])
})

test("with the option off an old act opens for reading only", async ({ page }) => {
  await setup(page, { ...act, posted: true, revision: 1 }, false)
  await page.goto(`${list}/${act.id}`)
  await expect(page.getByRole("button", { name: "Подписанные редакции" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Отменить проведение" })).toHaveCount(0)
})
