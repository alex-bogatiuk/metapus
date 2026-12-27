import { expect, test } from "@playwright/test"
import { historyPhrases } from "@/lib/object-history"
import type { ObjectHistoryChange, ObjectHistoryLine, ObjectHistoryRecord } from "@/types/generated/http-contracts"

const number = (text: string) => ({ kind: "number", text })
const text = (value: string) => ({ kind: "text", text: value })
const change = (label: string, old: string, now: string, derived = false): ObjectHistoryChange =>
  ({ label, old: number(old), new: number(now), hidden: false, derived })
const line = (kind: string, title: string, changes: ObjectHistoryChange[] = [], rest: Partial<ObjectHistoryLine> = {}): ObjectHistoryLine =>
  ({ kind, no: 2, title, changes, ...rest })
const record = (lines: ObjectHistoryLine[], rest: Partial<ObjectHistoryRecord> = {}, omitted = 0): ObjectHistoryRecord =>
  ({ id: "1", title: "Изменён", at: "2026-09-21T11:32:00", fields: [], totals: [], parts: [{ label: "Товары", lines, omitted }], ...rest })

test("lines that came, went or were replaced come first", () => {
  expect(historyPhrases(record([
    line("changed", "Колодки", [change("Количество", "1", "3"), change("Ставка НДС", "10", "22"), change("Всего", "1", "3", true)]),
    line("removed", "Фильтр"),
    line("added", ""),
    line("changed", "Масло", [change("Цена", "1", "2")], { was: text("Антифриз") }),
  ], { fields: [{ label: "Ключ", hidden: true, derived: false }] }, 21))).toEqual([
    "Удалена строка: Фильтр", "Добавлена строка № 2", "Замена: Антифриз → Масло", "Ключ: значение изменено",
    "Колодки: количество 1 → 3, ставка НДС 10 → 22", "Ещё 21 строка изменена",
  ])
})

test("amounts that follow from the others are told only alone", () => {
  expect(historyPhrases(record([line("changed", "Масло", [change("НДС", "1", "2", true)])]))).toEqual(["Масло: НДС 1 → 2"])
  expect(historyPhrases(record([], { totals: [change("Сумма документа", "1", "2")] }))).toEqual(["Сумма документа: 1 → 2"])
  expect(historyPhrases(record([]))).toEqual([])
})

test("a file that came or went is told without an arrow", () => {
  const file = (side: Partial<ObjectHistoryChange>): ObjectHistoryChange => ({ label: "Удалён файл", hidden: false, derived: false, ...side })
  expect(historyPhrases(record([], { fields: [file({ old: text("Акт.pdf") })] }))).toEqual(["Удалён файл: Акт.pdf"])
  expect(historyPhrases(record([], { fields: [file({ new: text("Акт.pdf") })] }))).toEqual(["Удалён файл: Акт.pdf"])
})
