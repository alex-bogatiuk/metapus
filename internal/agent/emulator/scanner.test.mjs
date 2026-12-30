// Run with Node's built-in TypeScript support. Only the detector comes from
// the application. Physical keys, scanner framing and serial chunks are modeled.
import assert from "node:assert/strict"
import { once } from "node:events"
import { readFile } from "node:fs/promises"
import { createServer } from "node:http"
import { test } from "node:test"
import { createScanDetector } from "../../../frontend/lib/barcode-scan.ts"

const sample = await readFile(new URL("./testdata/scan.bin", import.meta.url))
const gs = "\x1d"
const ru = "фисвуапршолдьтщзйкыегмцчня"

function* scannerKeys(text) {
  for (const c of text) {
    if (c === gs) {
      yield { code: "BracketRight", key: "ъ", ctrlKey: true }
    } else if (/[A-Za-z]/.test(c)) {
      const shiftKey = c === c.toUpperCase()
      const key = ru[c.toLowerCase().charCodeAt(0) - 97]
      if (shiftKey) yield { code: "ShiftLeft", key: "Shift" }
      yield { code: "Key" + c.toUpperCase(), shiftKey, key: shiftKey ? key.toUpperCase() : key }
    } else {
      yield { code: "Digit" + c, key: c }
    }
  }
  yield { code: "Enter", key: "Enter" }
}

function scan(keys, physical) {
  const detector = createScanDetector()
  let at = 0
  for (const e of keys) {
    at += 3
    let key = e.key
    if (physical && e.ctrlKey && e.code === "BracketRight") key = gs
    else if (e.ctrlKey) {
      // Mirrors useBarcodeScan's modifier handling.
      detector.reset()
      continue
    } else if (physical && e.code.startsWith("Key")) {
      key = e.shiftKey ? e.code[3] : e.code[3].toLowerCase()
    }
    const value = detector.push(key, at)
    if (value) return value
  }
  return ""
}

test("Data Matrix: Russian layout, mixed case, Ctrl+] and split serial reads", async t => {
  const received = []
  const server = createServer(async (req, res) => {
    const chunks = []
    for await (const chunk of req) chunks.push(chunk)
    received.push(Buffer.from(JSON.parse(Buffer.concat(chunks).toString()).mark))
    res.writeHead(204).end()
  })
  server.listen(0, "127.0.0.1")
  await once(server, "listening")
  t.after(() => server.close())
  async function send(mark) {
    const res = await fetch("http://127.0.0.1:" + server.address().port, {
      method: "POST", body: JSON.stringify({ mark }),
    })
    assert.equal(res.status, 204)
    return received.at(-1)
  }

  const keys = [...scannerKeys(sample.toString())]
  assert.notDeepEqual(await send(scan(keys, false)), sample)
  assert.deepEqual(await send(scan(keys, true)), sample)
  // Browser-like streaming decoding and agent-like byte buffering.
  for (let split = 1; split < sample.length; split++) {
    const chunks = [sample.subarray(0, split), sample.subarray(split)]
    const decoder = new TextDecoder("utf-8", { fatal: true })
    const web = decoder.decode(chunks[0], { stream: true }) + decoder.decode(chunks[1])
    assert.deepEqual(await send(web), sample)
    assert.deepEqual(await send(Buffer.concat(chunks).toString()), sample)
  }
})
