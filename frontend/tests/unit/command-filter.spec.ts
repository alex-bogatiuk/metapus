import { expect, test } from "@playwright/test"
import { COMMAND_RECORD_PREFIX, commandFilter } from "../../lib/command-filter"

const labels = ["Печать ценников и этикеток", "labels штрихкод"] as const
const score = (query: string, [title, keywords]: readonly [string, string]) => commandFilter(`nav:x ${title}`, query, [keywords])

test("a page is found by its words, in any order and with either е or ё", () => {
  expect(score("ценник", labels)).toBeGreaterThan(0)
  expect(score("этикеток печать", labels)).toBeGreaterThan(0)
  expect(score("  Штрихкод ", labels)).toBeGreaterThan(0)
  expect(score("расчет", ["Расчёты с покупателями", ""])).toBeGreaterThan(0)
})

test("letters scattered over a title are not a match", () => {
  expect(score("Бета Инвест", ["Банковские счета", "bank account"])).toBe(0)
  expect(score("Бета Инвест", labels)).toBe(0)
  expect(score("nav", labels)).toBe(0)
})

test("a record the server found stays whatever it was found by", () => {
  expect(commandFilter(`${COMMAND_RECORD_PREFIX}1 ООО Ромашка`, "7700000202")).toBe(1)
})
