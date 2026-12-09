import { createHash } from "node:crypto"
import { test, expect } from "@playwright/test"
import { Sha256, sha256Hex } from "../../lib/api/sha256"
import { holdsPermission } from "../../lib/permission-match"
import { chunkRange, fileProblem, isCancellable, isTerminal, missingFields, MAX_FILE_SIZE, MAX_WORKBOOK_SIZE } from "../../lib/register-import"
import type { RegisterimportField } from "../../types/generated/http-contracts"

const nodeHash = (bytes: Uint8Array) => createHash("sha256").update(bytes).digest("hex")

test("SHA-256 matches FIPS vectors and node for any split of the message", () => {
  expect(sha256Hex("")).toBe("e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")
  expect(sha256Hex("abc")).toBe("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
  expect(sha256Hex("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq"))
    .toBe("248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1")

  const message = Uint8Array.from({ length: 1000 }, (_, i) => (i * 31 + 7) & 0xff)
  for (const length of [0, 1, 55, 56, 63, 64, 65, 119, 120, 128, 1000]) {
    const part = message.subarray(0, length)
    const expected = nodeHash(part)
    expect(sha256Hex(part)).toBe(expected)
    for (const step of [1, 3, 63, 64, 65, 200]) {
      const hash = new Sha256()
      for (let offset = 0; offset < length; offset += step) hash.update(part.subarray(offset, offset + step))
      expect(hash.hex(), `length ${length}, step ${step}`).toBe(expected)
    }
  }
  // A view into a larger buffer is hashed from its own offset.
  expect(sha256Hex(message.subarray(13, 77))).toBe(nodeHash(message.subarray(13, 77)))
})

test("a starred segment grants any one segment, nothing else", () => {
  const codes = ["catalog:item:read", "register:sub_offer:import"]
  expect(holdsPermission(codes, "register:*:import")).toBe(true)
  expect(holdsPermission(codes, "register:sub_offer:import")).toBe(true)
  expect(holdsPermission(codes, "register:other:import")).toBe(false)
  expect(holdsPermission(["register:sub_offer:read"], "register:*:import")).toBe(false)
  expect(holdsPermission(["register:a:b:import"], "register:*:import")).toBe(false)
  expect(holdsPermission(["register:*:import"], "register:sub_offer:import")).toBe(false)
  expect(holdsPermission(undefined, "register:*:import")).toBe(false)
})

test("the browser refuses files the server would refuse before sending them", () => {
  expect(fileProblem("prices.csv", 10)).toBeUndefined()
  expect(fileProblem("prices.TXT", MAX_FILE_SIZE)).toBeUndefined()
  expect(fileProblem("prices.csv", MAX_FILE_SIZE + 1)).toBe("Файл больше 1 ГБ")
  expect(fileProblem("prices.xlsx", MAX_WORKBOOK_SIZE)).toBeUndefined()
  expect(fileProblem("prices.xlsx", MAX_WORKBOOK_SIZE + 1)).toContain("100 МБ")
  expect(fileProblem("prices.xls", 10)).toBe("Загрузить можно файл XLSX или CSV")
  expect(fileProblem("prices", 10)).toBe("Загрузить можно файл XLSX или CSV")
  expect(fileProblem("empty.csv", 0)).toBe("Файл пустой")
})

test("chunks cover the file without gaps, the last one short", () => {
  const size = 10 * 1024 + 5
  expect(chunkRange(size, 4096, 0)).toEqual([0, 4096])
  expect(chunkRange(size, 4096, 1)).toEqual([4096, 8192])
  expect(chunkRange(size, 4096, 2)).toEqual([8192, size])
})

test("a required field is filled by a column, the scope, or the fixed period", () => {
  const field = (column: string, required: boolean): RegisterimportField =>
    ({ column, label: column, type: "string", dimension: false, required })
  const fields = [field("period", true), field("supplier_id", true), field("price", false)]
  const missing = (mapping: Record<string, string>, scope: Record<string, string>, period: string) =>
    missingFields(fields, mapping, scope, period).map((f) => f.column)
  expect(missing({}, {}, "")).toEqual(["period", "supplier_id"])
  expect(missing({ Дата: "period", Поставщик: "supplier_id" }, {}, "")).toEqual([])
  expect(missing({ Поставщик: "" }, { supplier_id: " SUP " }, "01.02.2026")).toEqual([])
  expect(missing({}, { supplier_id: "  " }, " ")).toEqual(["period", "supplier_id"])
})

test("only unfinished jobs poll and can be cancelled", () => {
  for (const status of ["uploading", "queued", "running"]) {
    expect(isTerminal(status)).toBe(false)
    expect(isCancellable(status)).toBe(true)
  }
  expect(isTerminal("cancel_requested")).toBe(false)
  expect(isCancellable("cancel_requested")).toBe(false)
  for (const status of ["checked", "completed", "failed", "cancelled", "expired"]) {
    expect(isTerminal(status)).toBe(true)
    expect(isCancellable(status)).toBe(false)
  }
})
