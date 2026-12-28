import type { JsonObject, JsonValue } from "@/lib/json-value"
import type { MetadataField } from "@/lib/schemas/metadata"
import { MoneyDecimal } from "@/lib/money"
import { setCell } from "@/lib/table-part-rows"

/**
 * Calculated fields (meta:"calc:quantity*price") computed as the user types,
 * by the same rules as the server (internal/core/formula and v1 auto_calc):
 * numbers, sibling field names, + - * /, parentheses and unary minus in exact
 * decimal arithmetic; a quotient rounded to 16 places, division by zero = 0;
 * the result rounded half away from zero to the field's scale. A header can
 * total a table-part column, sum(items.amount). The server computes the
 * stored value; this one only keeps the form in step.
 */

type Decimal = InstanceType<typeof MoneyDecimal>

/** Places a quotient is rounded to (formula.DivisionPlaces on the server). */
const DIVISION_PLACES = 16

type FormulaNode =
    | { kind: "number"; value: Decimal }
    | { kind: "ref"; name: string }
    | { kind: "sum"; part: string; field: string }
    | { kind: "negate"; operand: FormulaNode }
    | { kind: "binary"; op: "+" | "-" | "*" | "/"; left: FormulaNode; right: FormulaNode }

/** A table-part column a formula totals: sum(part.field). */
export interface SumRef {
    part: string
    field: string
}

/** A formula's values: the row's own fields and the totals of its table parts' columns. */
export interface FormulaEnv {
    value: (name: string) => Decimal
    sum: (ref: SumRef) => Decimal
}

export interface Formula {
    source: string
    /** Names the formula reads, in order of first use. */
    vars: string[]
    /** Table-part columns the formula totals. */
    sums: SumRef[]
    evaluate: (env: FormulaEnv) => Decimal
}

const cache = new Map<string, Formula | null>()

/** Parses a formula; null when it does not parse (the server rejects it at registration). */
export function parseFormula(source: string): Formula | null {
    if (cache.has(source)) return cache.get(source) ?? null
    let pos = 0
    const vars: string[] = []
    const sums: SumRef[] = []
    const name = (): string => {
        skip()
        const start = pos
        if (/[\p{L}_]/u.test(source[pos] ?? "")) while (/[\p{L}\p{N}_]/u.test(source[pos] ?? "")) pos++
        return source.slice(start, pos)
    }
    const skip = () => { while (source[pos] === " " || source[pos] === "\t") pos++ }
    const peek = () => { skip(); return source[pos] ?? "" }
    const fail = (): never => { throw new Error(`formula ${source}`) }
    const sum = (): FormulaNode => {
        let left = product()
        for (let op = peek(); op === "+" || op === "-"; op = peek()) {
            pos++
            left = { kind: "binary", op, left, right: product() }
        }
        return left
    }
    const product = (): FormulaNode => {
        let left = unary()
        for (let op = peek(); op === "*" || op === "/"; op = peek()) {
            pos++
            left = { kind: "binary", op, left, right: unary() }
        }
        return left
    }
    const unary = (): FormulaNode => {
        if (peek() === "-") {
            pos++
            return { kind: "negate", operand: unary() }
        }
        return primary()
    }
    const primary = (): FormulaNode => {
        const c = peek()
        if (c === "(") {
            pos++
            const inner = sum()
            if (peek() !== ")") fail()
            pos++
            return inner
        }
        if (/[0-9]/.test(c)) {
            const start = pos
            while (/[0-9.]/.test(source[pos] ?? "")) pos++
            const text = source.slice(start, pos)
            if (!/^\d+(\.\d+)?$/.test(text)) fail()
            return { kind: "number", value: new MoneyDecimal(text) }
        }
        if (/[\p{L}_]/u.test(c)) {
            const word = name()
            if (peek() === "(") {
                // sum(part.field), the only function: the total of a table-part column.
                if (word !== "sum") fail()
                pos++
                const part = name()
                if (!part || peek() !== ".") fail()
                pos++
                const field = name()
                if (!field || peek() !== ")") fail()
                pos++
                if (!sums.some((ref) => ref.part === part && ref.field === field)) sums.push({ part, field })
                return { kind: "sum", part, field }
            }
            if (!vars.includes(word)) vars.push(word)
            return { kind: "ref", name: word }
        }
        return fail()
    }
    let formula: Formula | null = null
    try {
        if (peek() === "") fail()
        const root = sum()
        if (peek() !== "") fail()
        const run = (node: FormulaNode, env: FormulaEnv): Decimal => {
            switch (node.kind) {
                case "number": return node.value
                case "ref": return env.value(node.name)
                case "sum": return env.sum({ part: node.part, field: node.field })
                case "negate": return run(node.operand, env).neg()
                case "binary": {
                    const left = run(node.left, env)
                    const right = run(node.right, env)
                    if (node.op === "+") return left.plus(right)
                    if (node.op === "-") return left.minus(right)
                    if (node.op === "*") return left.times(right)
                    return right.isZero() ? new MoneyDecimal(0) : left.div(right).toDecimalPlaces(DIVISION_PLACES, MoneyDecimal.ROUND_HALF_UP)
                }
            }
        }
        formula = { source, vars, sums, evaluate: (env) => run(root, env) }
    } catch {
        formula = null
    }
    cache.set(source, formula)
    return formula
}

/**
 * The places a field's result is rounded to, as the server rounds by the Go
 * type: money (minor units) and integers whole, Quantity (valueScale 10000)
 * and decimals four places.
 */
export function formulaScale(field: MetadataField): number {
    if (field.type === "money" || field.type === "integer") return 0
    if (field.valueScale && field.valueScale > 1) return Math.round(Math.log10(field.valueScale))
    return field.scale ?? 4
}

/** Whether a cell has no value; zero is one. */
const isBlank = (value: JsonValue | undefined) => value === undefined || value === null || value === ""

function operand(value: JsonValue | undefined): Decimal {
    if (typeof value === "number" && Number.isFinite(value)) return new MoneyDecimal(value)
    if (typeof value === "string" && /^-?\d+(\.\d+)?$/.test(value.trim())) return new MoneyDecimal(value.trim())
    return new MoneyDecimal(0)
}

/** The calculated fields in the order they compute: one read by another goes first. */
function ordered(fields: readonly MetadataField[]): MetadataField[] {
    const calculated = new Map(fields.filter((field) => field.calc).map((field) => [field.name, field]))
    const out: MetadataField[] = []
    const seen = new Set<string>()
    const visit = (field: MetadataField, path: Set<string>) => {
        if (seen.has(field.name) || path.has(field.name)) return
        path.add(field.name)
        for (const name of parseFormula(field.calc ?? "")?.vars ?? []) {
            const dependency = calculated.get(name)
            if (dependency) visit(dependency, path)
        }
        seen.add(field.name)
        out.push(field)
    }
    calculated.forEach((field) => visit(field, new Set()))
    return out
}

/** Whether any of the fields is calculated. */
export function hasFormulas(fields: readonly MetadataField[]): boolean {
    return fields.some((field) => field.calc)
}

/**
 * Recomputes a row's calculated fields. Keeps each value's JSON type (a
 * decimal the server sends as text stays text) and returns the same object
 * when nothing changed.
 */
export function applyFormulas(row: JsonObject, fields: readonly MetadataField[]): JsonObject {
    let next = row
    for (const field of ordered(fields)) {
        const formula = parseFormula(field.calc ?? "")
        if (!formula) continue
        const row = next
        // Unknown while a value it reads is: what a shelf nobody has counted differs by.
        if (field.blank && formula.vars.some((name) => isBlank(row[name]))) {
            if (!isBlank(row[field.name])) next = { ...next, [field.name]: null }
            continue
        }
        const result = formula.evaluate({
            value: (name) => operand(row[name]),
            // A header totals its table part's lines, already recomputed by the part.
            sum: ({ part, field: column }) => {
                const lines = row[part]
                if (!Array.isArray(lines)) return new MoneyDecimal(0)
                return lines.reduce<Decimal>((total, line) =>
                    line && typeof line === "object" && !Array.isArray(line) ? total.plus(operand(line[column])) : total, new MoneyDecimal(0))
            },
        })
        const current = next[field.name]
        const value = wireNumber(result, field, current)
        if (current === value || (current !== undefined && current !== null && operand(current).equals(operand(value)) && typeof current === typeof value)) continue
        next = { ...next, [field.name]: value }
    }
    return next
}

/**
 * Refills the editable columns that follow another one (meta:"recalc:…") in
 * the lines the user has just changed, as 1C recalculates a line's amount by
 * its price and the price by the amount. A column refills when one the
 * formula reads (or only recalcOn) has changed, by the user or by a refill,
 * and keeps the value the user gave it in the same change. A column never
 * refills from a value worked out from it, so nothing goes round. While another number of
 * the formula is empty there is nothing to work out, and the value stays: an
 * amount typed before the quantity is not lost.
 *
 * The columns whose value belonged to the changed ones (meta:"clearOn:…")
 * empty, and the server works them out when the document is saved. Those that
 * follow an emptied one refill: a new item takes away the price, and the
 * amount with it. Those that belong to a refilled one empty after it. A
 * reference that belongs to a column of the line (ownerField) empties with it.
 *
 * A column that shows a field of a reference (meta:"from:…") empties when the
 * reference changes, and no formula that reads it runs until the form has
 * filled it (hooks/useReferenceValues).
 */
export function recalculateRows(before: readonly JsonObject[], after: JsonObject[], columns: readonly MetadataField[],
    keyOf: (row: JsonObject, index: number) => string, accepts: (column: MetadataField) => boolean): JsonObject[] {
    const following = columns.filter((column) => column.recalc && accepts(column))
    const belongsTo = new Map<string, string[]>()
    for (const column of columns) {
        const owner = column.ownerField && columns.some(({ name }) => name === column.ownerField) ? [column.ownerField] : []
        const names = [...column.clearOn ?? [], ...owner]
        if (names.length) belongsTo.set(column.name, names)
    }
    const clearing = columns.filter((column) => belongsTo.has(column.name) && accepts(column))
    const shown = columns.filter((column) => column.from)
    if (!following.length && !clearing.length && !shown.length) return after
    const numeric = new Set(columns.filter((column) => ["money", "integer", "number", "decimal"].includes(column.type)).map((column) => column.name))
    const differs = (a: JsonObject, b: JsonObject, name: string) =>
        numeric.has(name) ? !operand(a[name]).equals(operand(b[name])) : (a[name] ?? null) !== (b[name] ?? null)
    // A line moved or left after a removal is the same object: only edited and new ones are looked up.
    const kept = new Set(before)
    const stored = new Map(before.map((row, index) => [keyOf(row, index), row]))
    return after.map((row, index) => {
        if (kept.has(row)) return row
        const old = stored.get(keyOf(row, index)) ?? {}
        const emptied = new Set<string>()
        const clear = (line: JsonObject) => {
            const names = clearing
                .filter((column) => !emptied.has(column.name) && (line[column.name] ?? null) !== null
                    && !differs(old, row, column.name) && belongsTo.get(column.name)?.some((name) => differs(old, line, name)))
                .map((column) => column.name)
            names.forEach((name) => emptied.add(name))
            // A reference goes with the name the cell shows for it.
            return names.reduce((cells, name) => setCell([cells], 0, name, null, "")[0], line)
        }
        let next = clear(row)
        const unknown = new Set<string>()
        for (const column of shown) {
            const reference = column.from!.split(".")[0]
            if (!differs(old, next, reference) || differs(old, row, column.name) || isBlank(next[column.name])) continue
            next = { ...next, [column.name]: null }
            unknown.add(column.name)
        }
        const changed = (name: string) => !operand(old[name]).equals(operand(next[name]))
        // What each refilled column was worked out from, through the others.
        const sources = new Map<string, Set<string>>()
        for (let refilled = true; refilled;) {
            refilled = false
            for (const column of following) {
                const formula = parseFormula(column.recalc ?? "")
                if (!formula || sources.has(column.name) || !operand(old[column.name]).equals(operand(row[column.name]))) continue
                if (formula.vars.some((name) => unknown.has(name))) continue
                if (!(column.recalcOn ?? formula.vars).some((name) => changed(name) && !sources.get(name)?.has(column.name))) continue
                if (formula.vars.some((name) => !changed(name) && operand(next[name]).isZero())) continue
                const values = next
                const result = formula.evaluate({ value: (name) => operand(values[name]), sum: () => new MoneyDecimal(0) })
                next = { ...next, [column.name]: wireNumber(result, column, row[column.name]) }
                sources.set(column.name, new Set(formula.vars.flatMap((name) => [name, ...sources.get(name) ?? []])))
                refilled = true
            }
        }
        return clear(next)
    })
}

/** A result rounded to the field's scale in its JSON type: money (minor units) and decimals travel as text, other numbers as numbers. */
function wireNumber(result: Decimal, field: MetadataField, current: JsonValue | undefined): JsonValue {
    const rounded = result.toDecimalPlaces(formulaScale(field), MoneyDecimal.ROUND_HALF_UP)
    const text = typeof current === "string" || ((current === undefined || current === null) && (field.type === "decimal" || field.type === "money"))
    return text ? rounded.toFixed() : rounded.toNumber()
}

/** A formula for people: names replaced by the fields' labels ("Количество × Цена"). */
export function formulaLabel(source: string, fields: readonly MetadataField[], parts: readonly { name: string; label?: string; columns: readonly MetadataField[] }[] = []): string {
    const labels = new Map(fields.map((field) => [field.name, field.label || field.name]))
    const id = "[\\p{L}_][\\p{L}\\p{N}_]*"
    // One pass: sum(items.amount) → Σ «Товары: Сумма», a field name → its label.
    return source
        .replace(new RegExp(`sum\\s*\\(\\s*(${id})\\s*\\.\\s*(${id})\\s*\\)|(${id})`, "gu"), (match, partName?: string, column?: string, name?: string) => {
            if (!partName || !column) return labels.get(name ?? match) ?? match
            const part = parts.find((p) => p.name === partName)
            return `Σ «${part?.label || partName}: ${part?.columns.find((c) => c.name === column)?.label || column}»`
        })
        .replace(/\s*\*\s*/g, " × ").replace(/\s*\/\s*/g, " ÷ ").replace(/\s*([+-])\s*/g, " $1 ")
}
