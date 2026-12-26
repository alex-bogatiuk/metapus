import { expect, test } from "@playwright/test"
import { linkedMessage } from "../../lib/linked-message"

test("the documents a message names become links", () => {
  expect(linkedMessage("Накладная РН-1 оплачена. Сначала измените или отмените: ПКО-10, ПКО-1", [
    { name: "ПКО-1", url: "/documents/cash-receipts/1" },
    { name: "ПКО-10", url: "/documents/cash-receipts/10" },
  ])).toEqual([
    { text: "Накладная РН-1 оплачена. Сначала измените или отмените: " },
    { text: "ПКО-10", href: "/documents/cash-receipts/10" },
    { text: ", " },
    { text: "ПКО-1", href: "/documents/cash-receipts/1" },
  ])
})

test("two documents of one number lead to different pages", () => {
  expect(linkedMessage("№1, №1", [{ name: "№1", url: "/documents/a/1" }, { name: "№1", url: "/documents/b/1" }])
    .flatMap((part) => part.href ?? [])).toEqual(["/documents/a/1", "/documents/b/1"])
})

test("a message without objects, and an address outside the application, stay text", () => {
  for (const objects of [undefined, "x", [{ name: "ПКО-1" }], [{ name: "ПКО-1", url: "https://example.com" }], [{ name: "ПКО-1", url: "//example.com" }], [{ name: "ПКО-1", url: "javascript:alert(1)" }]]) {
    expect(linkedMessage("Отмените ПКО-1", objects)).toEqual([{ text: "Отмените ПКО-1" }])
  }
})
