import { test, expect } from "@playwright/test"
import { createScanDetector, scannerKey } from "../../lib/barcode-scan"
import { isMatrix, validMatrix, matrixColumn, scaledQuantity } from "../../configuration/trade/lib/marking"

test("Data Matrix retains GS, physical keyboard case and CIS across verification tails", () => {
  const keys = createScanDetector()
  const key = (key: string, code: string, ctrlKey = false, shiftKey = false) =>
    scannerKey({ key, code, ctrlKey, shiftKey, altKey: false, metaKey: false }, true)!
  const cis = "0104601234567893215AbC123456789"
  const input = [...cis.slice(0, 19), key("Ф", "KeyA", false, true), key("и", "KeyB"),
    ...cis.slice(21), key("Control", "ControlLeft"), key("ъ", "BracketRight", true), ..."93abcd"]
  input.forEach((v, i) => keys.push(v, i))
  const value = keys.push("Enter", input.length)!
  expect(value).toBe(cis + "\x1d93abcd")
  expect(validMatrix(value)).toBe(true)
  expect(validMatrix(cis + "93abcd")).toBe(false)
  expect(isMatrix(cis + "93abcd")).toBe(true)
  expect(validMatrix(value.replace("7893", "7892"))).toBe(false)
  expect(matrixColumn(value)?.identity(value.slice(0, -1) + "f")).toBe(cis)
  expect(matrixColumn("4601234567893")).toBeNull()
})

test("volumes have exact four-digit scale and never round up", () => {
  expect(scaledQuantity("4,5")).toBe(45000)
  expect(scaledQuantity("3.25")).toBe(32500)
  expect(scaledQuantity("0.0001")).toBe(1)
  for (const raw of ["0", "-1", "1.00001", "1e2", "999999999999"]) expect(scaledQuantity(raw)).toBeNull()
})
