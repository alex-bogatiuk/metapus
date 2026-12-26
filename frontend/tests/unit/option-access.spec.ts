import { expect, test } from "@playwright/test"
import { allowed, withEntityPermissions } from "@/lib/navigation-access"
import { registerNavigation } from "@/lib/navigation"
import { availableBasisTargets, entityOptionState, withEntityOptions } from "@/lib/option-access"
import type { EntityMeta } from "@/types/metadata"
import type { OptionResponse } from "@/types/generated/http-contracts"

const fleet: OptionResponse = {
  key: "fleet", label: "Автопарк", layer: "base", enabled: true, enabledByDefault: false, dependsOn: [],
}
const currency: EntityMeta = {
  key: "currency", name: "Currency", type: "catalog", routePrefix: "currencies",
  option: fleet.key, readPermission: "catalog:currency:read",
  presentation: { singular: "Валюта", plural: "Валюты" },
}
const free: EntityMeta = {
  ...currency, key: "organization", name: "Organization", routePrefix: "organizations", option: undefined,
}
const metadata = {
  loaded: true,
  byKey: { currency, organization: free },
  byRoute: { currencies: currency, organizations: free },
}
const hidden = [
  "/catalogs/currencies",
  "/catalogs/currencies/new",
  "/catalogs/currencies/new?copyFrom=source",
  "/catalogs/currencies/new?basisType=source&basisId=id",
]
const nonEntityPage = "/documents/crypto-adjustments"
const kept = ["/catalogs/currencies/retained", "/catalogs/organizations", "/settings"]
const items = [...hidden, ...kept].map((url) => ({ url }))

test("only free and enabled entities expose navigation and creation entry points", () => {
  const missing = { loaded: true, byRoute: { organizations: free }, byKey: { organization: free } }
  const cases = [
    { metadata: { loaded: false, byRoute: {}, byKey: {} }, status: "loaded", option: fleet, want: "metadata-pending" },
    { metadata: missing, status: "loaded", option: fleet, want: "free" },
    { metadata: { ...metadata, byRoute: { ...metadata.byRoute, currencies: { ...currency, option: undefined } } }, status: "idle", want: "free" },
    { metadata, status: "idle", want: "options-pending" },
    { metadata, status: "loading", want: "options-pending" },
    { metadata, status: "error", want: "options-error" },
    { metadata, status: "loaded", option: fleet, want: "enabled" },
    { metadata, status: "loaded", option: { ...fleet, enabled: false }, want: "disabled" },
    { metadata, status: "loaded", want: "disabled" },
  ] as const
  for (const entry of cases) {
    const options = { status: entry.status, byKey: new Map("option" in entry ? [[fleet.key, entry.option]] : []) }
    expect(entityOptionState("currencies", entry.metadata, options)).toBe(entry.want)
    expect(entityOptionState("crypto-adjustments", entry.metadata, options)).toBe(entry.metadata.loaded ? "free" : "metadata-pending")
    const visible = entry.want === "enabled" || entry.want === "free" ? [...hidden, ...kept] : kept
    expect(withEntityOptions([...items, { url: nonEntityPage }], entry.metadata, options).map(({ url }) => url))
      .toEqual(entry.metadata.loaded ? [...visible, nonEntityPage] : [kept[0], kept[2]])
  }
  expect(entityOptionState("currency", metadata, { status: "loaded", byKey: new Map([[fleet.key, fleet]]) })).toBe("enabled")
})

test("navigation and basis targets require the option and permission independently", () => {
  const nav = withEntityPermissions<{ url: string; permission?: string }>(
    hidden.map((url) => ({ url })), [currency],
  )
  const target = { target: currency.key, routePrefix: "currencies", label: "Цель", option: fleet.key, permission: "catalog:currency:create" }
  for (const enabled of [false, true]) {
    const options = { status: "loaded" as const, byKey: new Map([[fleet.key, { ...fleet, enabled }]]) }
    for (const permitted of [false, true]) {
      const has = (code: string) => permitted && code === target.permission
      expect(withEntityOptions(nav, metadata, options).filter((item) => allowed(item.permission, has)).map(({ url }) => url))
        .toEqual(enabled && permitted ? hidden.slice(1) : [])
      expect(availableBasisTargets([target], options, has)).toEqual(enabled && permitted ? [target] : [])
    }
  }
})

test("a page of an option follows it by its own entry and by a saved link to it", () => {
  const url = "/reports/option-access-probe"
  registerNavigation({ commands: [{ id: "report:option-access-probe", label: "Проба", url, keywords: "проба", section: "report", option: fleet.key }] })
  for (const enabled of [false, true]) {
    const options = { status: "loaded" as const, byKey: new Map([[fleet.key, { ...fleet, enabled }]]) }
    const entries = [{ url: "/registers/fleet_register", option: fleet.key }, { url: `${url}?variant=1` }]
    expect(withEntityOptions([...entries, { url: "/reports/other" }], metadata, options).map((entry) => entry.url))
      .toEqual([...(enabled ? entries.map((entry) => entry.url) : []), "/reports/other"])
  }
})
