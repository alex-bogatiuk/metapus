"use client"

import { Profiler, useRef, useState } from "react"
import { flushSync } from "react-dom"
import { DataTable, type Column } from "@/components/shared/data-table"
import { CustomerOrderCursorResponseSchema } from "@/configuration/trade/lib/generated/http-contract-schemas"
import type { CustomerOrderListRow } from "@/configuration/trade/types/generated/http-contracts"
import { formatCellValue } from "@/lib/metadata-columns"
import { useFormDraft } from "@/hooks/useFormDraft"
import { createTabStateKey } from "@/stores/useTabStateStore"

const columns: Column<CustomerOrderListRow>[] = [
    { key: "number", label: "Номер" },
    { key: "date", label: "Дата", render: row => formatCellValue(row.date, "date") },
    { key: "status", label: "Статус" },
]
const selected: string[] = []
const noop = () => {}
const draftKey = createTabStateKey<{ description: string }>("performance")
const formatUnit = { currency: { decimalPlaces: 2, symbol: "₽" } }

function percentile(samples: number[]) {
    const sorted = [...samples].sort((a, b) => a - b)
    return { p50: sorted[Math.floor(sorted.length * .5)], p95: sorted[Math.floor(sorted.length * .95)] }
}

export default function ListPerformancePage() {
    const [rows, setRows] = useState<CustomerOrderListRow[]>([])
    const [result, setResult] = useState("")
    const viewport = useRef<HTMLDivElement>(null)
    const actualDuration = useRef(0)
    const draft = useFormDraft("/stage7-profile", draftKey, { description: "" })
    async function run() {
        const response = await fetch("/api/v1/list?encoding=gzip")
        const raw = await response.text()
        const base = CustomerOrderCursorResponseSchema.parse(JSON.parse(raw))
        const results: Record<string, object> = {}
        for (const size of [100, 500]) {
            const data = Array.from({ length: size }, (_, i) => ({
                ...base.items[i % base.items.length],
                id: base.items[i % base.items.length].id + "-" + i,
            }))
            const serialized = JSON.stringify({ ...base, items: data })
            const times: Record<string, number[]> = { json: [], zod: [], formatting: [], money: [], react: [] }
            for (let i = 0; i < 55; i++) {
                let start = performance.now()
                const parsed = JSON.parse(serialized)
                const json = performance.now() - start
                start = performance.now()
                const decoded = CustomerOrderCursorResponseSchema.parse(parsed)
                const zod = performance.now() - start
                start = performance.now()
                for (const row of decoded.items) {
                    formatCellValue(row.date, "date")
                    formatCellValue(row.customer, "reference")
                    formatCellValue(row.version, "number")
                }
                const formatting = performance.now() - start
                start = performance.now()
                for (const row of decoded.items) formatCellValue(String(row.version * 12345), "money", formatUnit)
                const money = performance.now() - start
                actualDuration.current = 0
                flushSync(() => setRows(decoded.items))
                await new Promise<void>(resolve => requestAnimationFrame(() => resolve()))
                if (i >= 5) {
                    times.json.push(json)
                    times.zod.push(zod)
                    times.formatting.push(formatting)
                    times.money.push(money)
                    times.react.push(actualDuration.current)
                }
            }
            results[size] = { ...Object.fromEntries(Object.entries(times).map(([key, values]) => [key, percentile(values)])),
                renderedRows: viewport.current?.querySelectorAll("tr[data-row-id]").length }
        }
        setResult(JSON.stringify(results))
    }
    return <main className="p-4">
        <button type="button" onClick={() => void run()}>Run profile</button>
        <input aria-label="Draft input" value={draft.state.description} onChange={event => draft.setField("description", event.target.value)} />
        <pre data-testid="profile-result">{result}</pre>
        <div ref={viewport} style={{ height: 600, overflow: "auto" }}>
            <Profiler id="table" onRender={(_, __, duration) => { actualDuration.current += duration }}>
                <DataTable data={rows} columns={columns} selectedIds={selected} isAllSelected={false} isIndeterminate={false}
                    onToggleAll={noop} onToggleItem={noop} scrollContainerRef={viewport} />
            </Profiler>
        </div>
    </main>
}
