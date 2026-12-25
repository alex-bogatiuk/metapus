import { expect, test } from "@playwright/test"
import { groupEntities, permissionGroupId } from "@/lib/entity-groups"
import { securityEntities, withoutEntities } from "@/lib/security-entities"

test("the rights of an object are in the group of its metadata", () => {
  expect(permissionGroupId("catalog:item:read", { type: "catalog" })).toBe("catalog")
  expect(permissionGroupId("register:stock:read", { type: "register", registerKind: "accumulation" })).toBe("accumulation")
  expect(permissionGroupId("register:item_prices:import", { type: "register", registerKind: "information" })).toBe("information")
})

test("an object without metadata is grouped by its permission code", () => {
  expect(permissionGroupId("report:trade-sales:read")).toBe("report")
  expect(permissionGroupId("processing:print_labels:run")).toBe("processing")
  expect(permissionGroupId("closed_period:edit")).toBe("admin")
  expect(permissionGroupId("event_log:read")).toBe("admin")
})

test("groups keep one order, their objects are sorted by name, empty groups are left out", () => {
  const groups = groupEntities([
    { label: "Цены номенклатуры", group: "information" }, { label: "Запасы", group: "accumulation" },
    { label: "Курсы валют", group: "information" }, { label: "Номенклатура", group: "catalog" },
  ])
  expect(groups.map((g) => [g.label, g.items.map((e) => e.label)])).toEqual([
    ["Справочники", ["Номенклатура"]],
    ["Регистры накопления", ["Запасы"]],
    ["Регистры сведений", ["Курсы валют", "Цены номенклатуры"]],
  ])
})

test("a security profile offers the entities it does not restrict yet", () => {
  const { groups, registerKeys, labels } = securityEntities([
    { key: "item", name: "Item", type: "catalog", presentation: { singular: "Номенклатура" } },
    { key: "goods_issue", name: "GoodsIssue", type: "document", presentation: { singular: "Расходная накладная" } },
    { key: "stock", name: "stock", type: "register", registerKind: "accumulation", presentation: { singular: "Запасы" } },
    { key: "item_prices", name: "item_prices", type: "register", registerKind: "information", presentation: { singular: "Цены номенклатуры" } },
  ])
  expect(groups.map((g) => g.id)).toEqual(["catalog", "document", "accumulation", "information"])
  expect([...registerKeys]).toEqual(["stock", "item_prices"])
  expect(labels.stock).toBe("Запасы")
  expect(withoutEntities(groups, ["stock", "item"]).map((g) => [g.id, g.items.map((e) => e.value)])).toEqual([
    ["document", ["goods_issue"]], ["information", ["item_prices"]],
  ])
})
