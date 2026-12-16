import { expect, test } from "@playwright/test"
import { loadRuleFields } from "../../hooks/useSecurityPolicyRules"
import { api } from "../../lib/api"

test("rule hints and sandbox use the validated server dictionary", async () => {
  const nativeFetch = globalThis.fetch
  const fields = [
    { name: "recorderId", type: "string", label: "" },
    { name: "recordType", type: "string", label: "Вид движения" },
  ]
  const sample = { recorderId: "", recordType: "expense" }
  try {
    globalThis.fetch = async (url) => {
      expect(String(url)).toMatch(/\/security\/rules\/fields\/probe$/)
      return Response.json({ fields, sample })
    }
    expect(await api.security.rules.fields("probe")).toEqual({ fields, sample })
    const editor = await loadRuleFields("probe")
    expect(editor.fields).toEqual(fields)
    expect(JSON.parse(editor.sandboxDoc)).toEqual(sample)
    for (const invalid of [{ fields: [{ name: "recordType" }], sample }, { fields, sample: [] }]) {
      globalThis.fetch = async () => Response.json(invalid)
      await expect(api.security.rules.fields("probe")).rejects.toThrow()
    }
  } finally {
    globalThis.fetch = nativeFetch
  }
})
