"use client"

import { useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { registersApi, type RegisterRow } from "@/lib/api/registers"
import type { JsonValue } from "@/lib/json-value"

function name(value: JsonValue) {
  return value && typeof value === "object" && !Array.isArray(value) && typeof value.name === "string" ? value.name : "—"
}

function History({ id, register, field }: { id: string; register: string; field: string }) {
  const [rows, setRows] = useState<RegisterRow[]>([])
  const [next, setNext] = useState<string>()
  const [loading, setLoading] = useState(false)
  const [failed, setFailed] = useState(false)
  const request = useRef(0)

  async function load(after?: string) {
    const current = ++request.current
    setLoading(true)
    setFailed(false)
    if (!after) {
      setRows([])
      setNext(undefined)
    }
    try {
      const page = await registersApi.list(register, {
        filter: [{ field, fieldType: "reference", operator: "eq", value: id }],
        limit: 20, skipCount: true, after,
      })
      if (current !== request.current) return
      setRows(previous => after ? [...previous, ...page.items] : page.items)
      setNext(page.hasMore ? page.nextCursor : undefined)
    } catch {
      if (current === request.current) setFailed(true)
    } finally {
      if (current === request.current) setLoading(false)
    }
  }

  return (
    <details className="rounded-md border p-3 text-sm" onToggle={event => {
      if (event.currentTarget.open) void load()
    }}>
      <summary className="cursor-pointer font-medium">История состояний</summary>
      <ol aria-busy={loading} className="mt-2 divide-y">
        {rows.map(row => (
          <li key={row.id} className="flex flex-wrap gap-x-4 py-2">
            {typeof row.period === "string" && <time dateTime={row.period}>{new Date(row.period).toLocaleString("ru-RU")}</time>}
            <span>{name(row.state)}</span>
            <span className="text-muted-foreground">{name(row.author)}</span>
          </li>
        ))}
      </ol>
      <div role="status">
        {loading ? "Загрузка…" : failed ? "Не удалось загрузить историю" : !rows.length && "Изменений пока нет"}
      </div>
      <Button type="button" variant="ghost" size="sm" disabled={loading} onClick={() => void load()}>Обновить</Button>
      {next && <Button type="button" variant="outline" size="sm" disabled={loading} onClick={() => void load(next)}>Показать ещё</Button>}
    </details>
  )
}

export function WorkOrderHistory({ id }: { id: string }) {
  return <History key={id} id={id} register="work_order_history" field="work_order_id" />
}

export function CustomerOrderHistory({ id }: { id: string }) {
  return <History key={id} id={id} register="order_state_history" field="customer_order_id" />
}
