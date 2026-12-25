import { expect, test } from "@playwright/test"
import { comparePermissionActions, permissionActionLabel, permissionResourceLabel } from "@/lib/permission-actions"

test("a permission is named by its action, a special one by the server", () => {
  expect(permissionActionLabel({ action: "read", name: "Заказы: чтение" })).toBe("Чтение")
  expect(permissionActionLabel({ action: "reopen", name: "Заказы: возобновление закрытого заказа" })).toBe("Возобновление закрытого заказа")
  expect(permissionActionLabel({ action: "edit", name: "Изменение документов в закрытом периоде" })).toBe("Изменение документов в закрытом периоде")
  expect(permissionActionLabel({ action: "apply", name: "Цены: запись: в справочник" }, "Цены")).toBe("Запись: в справочник")
  expect(permissionActionLabel({ action: "constructor", name: "" })).toBe("constructor")
})

test("special permissions follow the standard ones", () => {
  const sorted = ["reopen", "unpost", "read", "create"].map((action) => ({ action })).sort(comparePermissionActions)
  expect(sorted.map((a) => a.action)).toEqual(["read", "create", "unpost", "reopen"])
})

test("an object is named by metadata, the registry or the server, not by its code", () => {
  const read = (name: string) => [{ action: "read", name }]
  expect(permissionResourceLabel("item", read("Товары: чтение"), () => "Номенклатура")).toBe("Номенклатура")
  expect(permissionResourceLabel("report_sales", read("Продажи: по дням: чтение"))).toBe("Продажи: по дням")
  expect(permissionResourceLabel("processing_prices", [
    { action: "apply", name: "Цены: запись: в справочник" }, { action: "run", name: "Цены: запуск" },
  ])).toBe("Цены")
  expect(permissionResourceLabel("probe", read("Чтение проб"))).toBe("probe")
})

test("the platform's own permissions have named objects", () => {
  for (const [resource, action, name, label] of [
    ["system", "admin", "Администрирование системы", "Система"],
    ["event_log", "read", "Журнал событий: чтение", "Журнал событий"],
    ["worker_job", "read", "Фоновые задания: чтение", "Фоновые задания"],
    ["closed_period", "edit", "Изменение документов в закрытом периоде", "Закрытый период"],
  ]) expect(permissionResourceLabel(resource, [{ action, name }])).toBe(label)
})
