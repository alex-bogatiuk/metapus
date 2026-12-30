import { test, expect } from "@playwright/test"
import { Star } from "lucide-react"
import { buildNavigation, getNavigation, registerNavigation, type NavSection } from "../../lib/navigation"
import { withoutRepeatedSections, withProcessings } from "../../lib/navigation-areas"
import { getStaticNavItems } from "../../lib/command-nav-items"
import { getProfilePresets, registerProfilePreset } from "../../lib/security-registry"
import { EQUIPMENT_READ, EVENT_LOG_READ, SYSTEM_ADMIN, WORKER_JOB_READ } from "../../lib/system-permissions"
import type { ProcessingSummary } from "../../types/generated/http-contracts"
import { automotiveNavigation } from "../../configuration/automotive/lib/navigation"
import { registerCryptoNavigation } from "../../configuration/crypto/lib/navigation"
import { tradeNavigation } from "../../configuration/trade/lib/navigation"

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
    ["/admin/equipment", "sys:equipment", EQUIPMENT_READ],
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
  expect(items.find(i => i.url === "/admin/equipment")?.option).toBe("equipment")
  expect(commands.find(c => c.id === "sys:equipment")?.option).toBe("equipment")
})

const entries = (sections: NavSection[]) => sections.flatMap(s => s.groups).flatMap(g => g.items)
const places = (sections: NavSection[]) => entries(sections).map(i => i.url ?? i.entityKey)
const repeated = (sections: NavSection[]) => places(sections).filter((place, index, all) => all.indexOf(place) !== index)

test("a page has one place in a menu grouped by kind", () => {
  // A configuration another test file registered in this worker is not added twice.
  if (!entries(getNavigation().sections).some(i => i.entityKey === "crypto_invoice")) registerCryptoNavigation()
  const { sections } = getNavigation()
  expect(repeated(sections)).toEqual([])
  // The server lists these among processings, so the menu shows them there.
  expect(places(sections)).not.toContain("/admin/find-references")
  expect(places(sections)).not.toContain("/admin/marked-objects")
})

test("a menu grouped by area keeps every platform page and repeats a page only between areas", () => {
  const platform = buildNavigation([])
  for (const applied of [[tradeNavigation], [tradeNavigation, automotiveNavigation]]) {
    const { sections } = buildNavigation(applied)
    expect(sections.map(s => s.title)).toEqual(["Администрирование", "Продажи", "Закупки и склад", "Деньги", "Учёт"])
    expect(places(platform.sections).filter(place => !places(sections).includes(place))).toEqual([])
    for (const section of sections) expect(repeated([section]), section.title).toEqual([])
    // What works for the whole system stays in one place.
    const administration = places(sections.filter(s => s.title === "Администрирование"))
    expect(repeated(sections).filter(place => administration.includes(place))).toEqual([])
  }
})

const processing = (key: string, subsystem: string, option?: string): ProcessingSummary =>
  ({ key, label: key, description: `${key}!`, subsystem, ...(option ? { option } : {}), url: `/processings/${key}`, permission: "" })
const group = (sections: NavSection[], title: string, label: string) =>
  sections.find(s => s.title === title)?.groups.find(g => g.label === label)?.items.map(i => i.url)

test("processings go to the area that lists them, the others to the place for tools", () => {
  const trade = buildNavigation([tradeNavigation])
  const sections = withProcessings(trade, [
    processing("change_catalog", "Справочники"),
    processing("print_labels", "Закупки и склад"),
    processing("vehicle_handover", "Продажи", "auto_service"),
  ])
  expect(group(sections, "Закупки и склад", "Действия")).toEqual(["/processings/print_labels"])
  expect(group(sections, "Администрирование", "Данные")).toEqual(["/processings", "/processings/change_catalog", "/processings/vehicle_handover"])
  const handoverItem = sections
    .find(s => s.title === "Администрирование")
    ?.groups.find(g => g.label === "Данные")
    ?.items.find(i => i.entityKey === "processing:vehicle_handover")
  expect(handoverItem?.option).toBe("auto_service")
  // Called again, as after a new answer of the server, it starts from the same navigation.
  expect(group(withProcessings(trade, []), "Администрирование", "Данные")).toEqual([])
  expect(group(withProcessings(trade, []), "Закупки и склад", "Действия")).toEqual([])

  const own = withProcessings(buildNavigation([]), [processing("change_catalog", "Справочники")]).at(-1)
  expect(own?.title).toBe("Обработки")
  expect(own?.groups.map(g => g.label)).toEqual(["Обзор", "Справочники"])
})

test("a section is left out only when the others have all its pages", () => {
  const section = (title: string, ...urls: string[]) => ({ title, groups: [{ items: urls.map(url => ({ url })) }] })
  const shown = (...sections: ReturnType<typeof section>[]) => withoutRepeatedSections(sections).map(s => s.title)
  expect(shown(section("sales", "a", "b"), section("stock", "a"), section("money", "a", "b", "c"))).toEqual(["money"])
  expect(shown(section("sales", "a"), section("stock", "a"), section("money", "a"))).toEqual(["sales"])
  expect(shown(section("sales", "a", "x"), section("stock", "a", "y"))).toEqual(["sales", "stock"])
})
