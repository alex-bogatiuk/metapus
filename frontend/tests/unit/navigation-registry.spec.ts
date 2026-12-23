import { test, expect } from "@playwright/test"
import { Star } from "lucide-react"
import { getNavigation, registerNavigation } from "../../lib/navigation"
import { getStaticNavItems } from "../../lib/command-nav-items"
import { getProfilePresets, registerProfilePreset } from "../../lib/security-registry"
import { EVENT_LOG_READ, SYSTEM_ADMIN, WORKER_JOB_READ } from "../../lib/system-permissions"
import { registerAutomotiveNavigation } from "../../configuration/automotive/lib/navigation"
import { registerCryptoNavigation } from "../../configuration/crypto/lib/navigation"
import { registerTradeNavigation } from "../../configuration/trade/lib/navigation"

test("a contribution extends groups, inserts groups at their anchors", () => {
  registerNavigation({
    sections: [
      {
        section: "Справочники",
        groups: [
          { label: "Бизнес и контрагенты", prepend: true, items: [{ entityKey: "probe_first", fallback: "Первый" }] },
          { label: "Новая группа", after: "Бизнес и контрагенты", items: [{ entityKey: "probe_group", fallback: "Группа" }] },
          { label: "Интеграции", items: [{ entityKey: "probe_last", fallback: "Последний" }] },
        ],
      },
      { section: "Новый раздел", icon: Star, groups: [{ label: "Г", items: [{ entityKey: "probe_section", fallback: "Р" }] }] },
    ],
    commands: [{ id: "nav:probe", label: "Проба", url: "/probe", keywords: "проба", section: "navigate" }],
  })
  const { sections } = getNavigation()
  const catalogs = sections.find(s => s.title === "Справочники")!
  // Other test files in this worker may have registered the application configuration too.
  const labels = catalogs.groups.map(g => g.label)
  expect(labels.slice(0, 2)).toEqual(["Бизнес и контрагенты", "Новая группа"])
  expect(labels.indexOf("Интеграции")).toBeLessThan(labels.indexOf("Финансы и валюты"))
  expect(catalogs.groups[0].items[0].entityKey).toBe("probe_first")
  expect(catalogs.groups.find(g => g.label === "Интеграции")?.items.at(-1)?.entityKey).toBe("probe_last")
  expect(sections.at(-1)?.title).toBe("Новый раздел")
  const command = getStaticNavItems().find(i => i.id === "nav:probe")
  expect(command?.icon).toBeDefined()
})

test("a preset goes after its anchor and an extension adds to an existing preset", () => {
  registerProfilePreset({ code: "probe", name: "Проба", description: "", icon: Star, dimensions: {}, fieldPolicies: [], after: "viewer" })
  registerProfilePreset({ code: "viewer", fieldPolicies: [{ entityName: "Probe", action: "read", allowedFields: ["*", "-secret"] }] })
  const presets = getProfilePresets()
  const codes = presets.map(p => p.code)
  expect(codes.indexOf("probe")).toBe(codes.indexOf("viewer") + 1)
  expect(presets.find(p => p.code === "viewer")?.fieldPolicies.at(-1)?.entityName).toBe("Probe")
})

test("administration pages and commands require their permissions", () => {
  const { sections, commands } = getNavigation()
  const items = sections.flatMap(s => s.groups).flatMap(g => g.items)
  for (const [url, id, permission] of [
    ["/admin/users", "sys:users", SYSTEM_ADMIN],
    ["/admin/security-profiles", "sys:security-profiles", SYSTEM_ADMIN],
    ["/admin/access-matrix", "sys:access-matrix", SYSTEM_ADMIN],
    ["/settings", "sys:settings", SYSTEM_ADMIN],
    ["/admin/integrations", "sys:integrations", SYSTEM_ADMIN],
    ["/admin/print-templates", "sys:print-templates", SYSTEM_ADMIN],
    ["/admin/event-log", "sys:event-log", EVENT_LOG_READ],
    ["/admin/worker-jobs", "sys:worker-jobs", WORKER_JOB_READ],
    ["/admin/maintenance", "sys:maintenance", SYSTEM_ADMIN],
    ["/admin/tenants", "sys:tenants", SYSTEM_ADMIN],
    ["/admin/about", "sys:about", SYSTEM_ADMIN],
  ]) {
    const item = items.find(i => i.url === url)
    const command = commands.find(c => c.id === id)
    expect(item?.permission, url).toBe(permission)
    expect(command?.permission, id).toBe(permission)
    expect(command?.label, id).toBe(item?.fallback)
  }
  expect(commands.find(c => c.id === "sys:automation-rules")?.permission).toBe(SYSTEM_ADMIN)
})

test("a page has one place in the menu", () => {
  const items = () => getNavigation().sections.flatMap(s => s.groups).flatMap(g => g.items)
  // A configuration another test file registered in this worker is not added twice.
  for (const [key, register] of [
    ["crypto_invoice", registerCryptoNavigation],
    ["customer_order", registerTradeNavigation],
    ["part_brand", registerAutomotiveNavigation],
  ] as const) {
    if (!items().some(i => i.entityKey === key)) register()
  }
  const places = items().flatMap(i => i.url ? [i.entityKey, i.url] : [i.entityKey])
  expect(places.filter((place, index) => places.indexOf(place) !== index)).toEqual([])
  // The server lists these among processings, so the menu shows them in «Обработки».
  expect(places).not.toContain("/admin/find-references")
  expect(places).not.toContain("/admin/marked-objects")
})
