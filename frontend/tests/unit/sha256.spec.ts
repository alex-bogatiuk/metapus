import { createHash, randomBytes } from "node:crypto"
import { test, expect } from "@playwright/test"
import { sha256Hex } from "../../lib/api/sha256"

const reference = (text: string) => createHash("sha256").update(text, "utf8").digest("hex")

test("request body digests match SHA-256 at block boundaries and for any UTF-8 text", () => {
  expect(sha256Hex("")).toBe("e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")
  expect(sha256Hex("abc")).toBe("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
  for (const length of [55, 56, 63, 64, 65, 119, 120, 1000]) {
    const text = "x".repeat(length)
    expect(sha256Hex(text), `${length} bytes`).toBe(reference(text))
  }
  const samples = ['{"password":"секрет","apiKey":"🔑"}', "€".repeat(30)]
  for (let i = 0; i < 50; i++) samples.push(randomBytes(i * 7).toString("base64") + "ё漢")
  for (const text of samples) expect(sha256Hex(text)).toBe(reference(text))
})
