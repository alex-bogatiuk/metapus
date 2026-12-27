import { test, expect } from "@playwright/test"
import { headerDsl, isChecked, policyKey, withAttachments, type EntityMeta } from "../../components/settings/fls-dsl"

// /meta of a document: fields carry their policy key, the editor writes it.
const meta: EntityMeta = {
  name: "Probe", type: "document",
  fields: [
    { name: "id", policyKey: "id", type: "string" },
    { name: "version", policyKey: "version", type: "integer" },
    { name: "isoCode", policyKey: "iso_code", type: "string" },
    { name: "counterpartyId", policyKey: "counterparty_id", type: "reference" },
    { name: "name", policyKey: "name", type: "string" },
    { name: "computed", type: "string" },
  ],
  tableParts: [{ name: "lines", columns: [{ name: "unitPrice", policyKey: "unit_price", type: "money" }] }],
}

test("the editor names fields by the column the server checks", () => {
  expect(meta.fields.map(policyKey)).toEqual(["id", "version", "iso_code", "counterparty_id", "name", "computed"])
  expect(policyKey(meta.tableParts![0].columns[0])).toBe("unit_price")
})

test("an exclusion names the column", () => {
  const dsl = headerDsl(meta, new Set(["counterparty_id", "name", "computed"]))
  expect(dsl).toEqual(["*", "-iso_code"])
  expect(isChecked(dsl, "iso_code")).toBe(false)
  expect(isChecked(dsl, "counterparty_id")).toBe(true)
})

test("a whitelist keeps the envelope and the table parts", () => {
  const dsl = headerDsl(meta, new Set(["iso_code"]))
  expect(dsl).toEqual(["iso_code", "id", "version", "lines"])
  expect(isChecked(dsl, "iso_code")).toBe(true)
  expect(isChecked(dsl, "name")).toBe(false)
})

test("the files are closed like a field, where the object keeps them", () => {
  const fields = withAttachments({ ...meta, attachments: true }).fields
  expect(fields.map(policyKey)).toEqual([...meta.fields.map(policyKey), "attachments"])
  expect(withAttachments(meta).fields).toEqual(meta.fields)
})
