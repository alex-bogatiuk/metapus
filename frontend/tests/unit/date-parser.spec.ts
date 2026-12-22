import { expect, test } from "@playwright/test"
import { dateMask, editDateText } from "../../lib/date-parser"

test("the mask follows the user's date format", () => {
  expect(["dd.MM.yyyy", "yyyy-MM-dd", "MM/dd/yyyy"].map(dateMask)).toEqual(["дд.мм.гггг", "гггг-мм-дд", "мм/дд/гггг"])
})

/** "|" is the caret. */
const edit = (text: string, format = "dd.MM.yyyy") => {
  const caret = text.indexOf("|")
  const next = editDateText(text.replace("|", ""), caret, format)
  return `${next.text.slice(0, next.caret)}|${next.text.slice(next.caret)}`
}

test("an edit keeps the caret after the same digit", () => {
  expect(edit("1012|")).toBe("10.12|")
  expect(edit("10.1|.2026")).toBe("10.1|2.026")
  expect(edit("10.11|2.026")).toBe("10.11|.2026")
  expect(edit("20261|", "yyyy-MM-dd")).toBe("2026-1|")
  expect(edit("|")).toBe("|")
})

test("a digit typed into a full date replaces the next one", () => {
  expect(edit("0|10.12.2026")).toBe("0|0.12.2026")
  expect(edit("10.0|12.2026")).toBe("10.0|2.2026")
  expect(edit("10.12.20267|")).toBe("10.12.2026|")
  expect(edit("15.02.2026|10.12.2026")).toBe("15.02.2026|")
})
