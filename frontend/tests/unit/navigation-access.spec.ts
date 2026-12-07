import { test, expect } from "@playwright/test"
import { allowed, entityCreatePermission, withEntityPermissions } from "../../lib/navigation-access"
import { getDynamicNavItems } from "../../lib/command-nav-items"
import type { EntityMeta } from "../../types/metadata"

const probe = {
  key: "nav_probe",
  name: "NavProbe",
  type: "catalog",
  routePrefix: "nav-probes",
  presentation: { singular: "Проба", plural: "Пробы", newLabel: "Новая проба", genitive: "пробы" },
  readPermission: "catalog:nav_probe:read",
} as EntityMeta

const open = { ...probe, key: "nav_open", routePrefix: "nav-opens", readPermission: undefined } as EntityMeta

test("palette entries inherit permissions from the entity or the exact registered path", () => {
  const items = withEntityPermissions([
    { url: "/catalogs/nav-probes" },
    { url: "/catalogs/nav-probes/new" },
    { url: "/catalogs/nav-probes", permission: "custom:explicit" },
    { url: "/catalogs/nav-opens" },
    { url: "/settings" },
    { url: "/settings/?section=functional-options" },
    { url: "/settings/another-page" },
    { url: "/catalogs/nav-probes/existing-id" },
  ], [probe, open])
  expect(items.map(i => i.permission)).toEqual([
    "catalog:nav_probe:read",
    "catalog:nav_probe:create",
    "custom:explicit",
    undefined,
    "system:admin",
    "system:admin",
    undefined,
    undefined,
  ])
  expect(entityCreatePermission(probe)).toBe("catalog:nav_probe:create")

  // Documents declare a singular route; palette entries may use it as is.
  const doc = { ...probe, key: "nav_doc", type: "document", routePrefix: "nav-doc", readPermission: "document:nav_doc:read" } as EntityMeta
  const entries: { url: string; permission?: string }[] = [{ url: "/documents/nav-doc" }, { url: "/documents/nav-docs" }, { url: "/documents/nav-doc/new" }]
  expect(withEntityPermissions(entries, [doc])
    .map(i => i.permission)).toEqual(["document:nav_doc:read", "document:nav_doc:read", "document:nav_doc:create"])
})

test("an automatically listed entity carries its read permission", () => {
  const [item] = getDynamicNavItems([probe])
  expect(item.url).toBe("/catalogs/nav-probes")
  expect(item.permission).toBe("catalog:nav_probe:read")

  const granted = new Set(["catalog:nav_probe:read"])
  expect(allowed(item.permission, code => granted.has(code))).toBe(true)
  expect(allowed(item.permission, () => false)).toBe(false)
  expect(allowed(undefined, () => false)).toBe(true)
})
