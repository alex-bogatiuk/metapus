import { expect, test } from "@playwright/test"
import { basedOnUrl, basisChoiceQuery } from "@/lib/basis-choice"

test("only the references chosen beforehand go with the request of the draft", () => {
  expect(basisChoiceQuery(null)).toBe("")
  expect(basisChoiceQuery(new URLSearchParams("basisType=work_order&basisId=1&draft=2"))).toBe("")
  expect(basisChoiceQuery(new URLSearchParams("basisId=1&basis.warehouseId=w1&basis.recipientId="))).toBe("?warehouseId=w1")
})

test("a page of a new document carries its source and choice, and a draft of its own for each", () => {
  const plain = new URL(basedOnUrl("workshop-issues", "work_order", "o1", { warehouseId: undefined }), "http://localhost")
  expect(plain.pathname).toBe("/documents/workshop-issues/new")
  expect(Object.fromEntries(plain.searchParams)).toEqual({ basisType: "work_order", basisId: "o1", draft: "o1" })
  const chosen = new URL(basedOnUrl("workshop-issues", "work_order", "o1", { warehouseId: "w1" }), "http://localhost")
  expect(chosen.searchParams.get("draft")).toBe("o1.w1")
  expect(basisChoiceQuery(chosen.searchParams)).toBe("?warehouseId=w1")
})
