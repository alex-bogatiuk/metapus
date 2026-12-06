import { expect, test } from "@playwright/test"
import { jsonObjectSchema } from "../../lib/json-value"
import { registerHTTPRoutes } from "../../lib/http-contracts"
import { batchProgressSchema } from "../../lib/schemas/events"
import { fetchSSE } from "../../lib/sse-fetch"

const path = "/sse-test/batch-action-by-filter"
registerHTTPRoutes([{ scope: "api", method: "POST", path, request: jsonObjectSchema, requestFields: [], response: null, optionalRequest: false }])

const complete = { type: "completed", total: 2, processed: 2, success: 1, failed: 1 }
const nativeFetch = globalThis.fetch
test.afterEach(() => { globalThis.fetch = nativeFetch })

for (const contentType of ["application/json", "text/plain", undefined]) {
  test(`rejects a successful response with content type ${contentType ?? "(absent)"} without dispatching events`, async () => {
    globalThis.fetch = async () => new Response(new TextEncoder().encode(JSON.stringify(complete)), {
      headers: contentType ? { "Content-Type": contentType } : undefined,
    })
    const events: object[] = []
    await expect(fetchSSE(path, {}, batchProgressSchema, event => events.push(event)))
      .rejects.toThrow("Ожидался поток событий")
    expect(events).toEqual([])
  })
}

test("decodes started, progress and completed from an event stream with a charset", async () => {
  const sent = [
    { type: "started", total: 2, processed: 0, success: 0, failed: 0 },
    { type: "progress", total: 2, processed: 1, success: 1, failed: 0 },
    complete,
  ]
  globalThis.fetch = async (_url, init) => {
    expect(new Headers(init?.headers).get("Accept")).toBe("text/event-stream")
    return new Response(sent.map(event => `data: ${JSON.stringify(event)}\n\n`).join(""), {
      headers: { "Content-Type": "text/event-stream; charset=utf-8" },
    })
  }
  const events: object[] = []
  await fetchSSE(path, {}, batchProgressSchema, event => events.push(event))
  expect(events).toEqual(sent)
})
