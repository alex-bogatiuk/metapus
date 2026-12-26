import { expect, test } from "@playwright/test"
import { TAB_NARROWEST, TAB_WIDEST, tabWidths } from "../../lib/tab-widths"

// What the titles of trade need, px.
const needs = [192, 144, 139, 206, 251, 143, 98, 155, 252, 113]
const widths = (count: number, room = 1230) => tabWidths(needs.slice(0, count), room, TAB_NARROWEST)
const total = (values: number[]) => values.reduce((sum, value) => sum + value, 0)

test("tabs are equal while they fit", () => {
  expect(widths(1)).toEqual([TAB_WIDEST])
  expect(widths(5)).toEqual(Array(5).fill(TAB_WIDEST))
  expect(widths(0)).toEqual([])
})

test("short tabs give up their empty space before a long one is shortened", () => {
  const six = widths(6)
  expect(six.slice(3, 5)).toEqual([206, 236])
  expect(new Set([six[0], six[1], six[2], six[5]]).size).toBe(1)
  expect(six[0]).toBeGreaterThan(192)
  // The longest give way together, the short ones stay whole.
  const eight = widths(8)
  expect(eight.slice(1, 3)).toEqual([144, 139])
  expect(eight[0]).toBe(eight[3])
  expect(eight[0]).toBe(eight[4])
  expect(eight[0]).toBeLessThan(192)
})

test("the strip is filled and never overflows until the tabs are at their narrowest", () => {
  const wrong: string[] = []
  for (let room = 300; room <= 2400; room += 7) {
    for (let count = 1; count <= needs.length; count++) {
      const used = total(widths(count, room))
      const floor = total(needs.slice(0, count).map((need) => Math.min(need, TAB_NARROWEST)))
      const filled = used <= room && used > Math.min(room, count * TAB_WIDEST) - count - 1
      if (floor >= room ? used !== floor : !filled) wrong.push(`${count} tabs in ${room}: ${used}`)
    }
  }
  expect(wrong).toEqual([])
})

test("a little less room changes every tab only a little", () => {
  let step = 0
  for (let count = 2; count <= needs.length; count++) {
    let before = widths(count, 2400)
    for (let room = 2399; room > 300; room--) {
      const after = widths(count, room)
      step = Math.max(step, ...after.map((width, i) => Math.abs(width - before[i])))
      before = after
    }
  }
  expect(step).toBeLessThanOrEqual(2)
})
