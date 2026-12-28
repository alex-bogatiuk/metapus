"use client"

import Link from "next/link"
import { useRef, useState, type ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import type { WorkshopIssueListRow, WorkshopReturnListRow } from "@/configuration/trade/types/generated/http-contracts"
import { usePermissions } from "@/hooks/use-permissions"
import { apiFetch, buildListQS } from "@/lib/api"
import { parseWireDate } from "@/lib/calendar-date"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import type { CursorListResponse } from "@/types/common"

const kinds = [
  { route: "workshop-issues", permission: "document:workshop_issue:read", label: "Выдача в цех" },
  { route: "workshop-returns", permission: "document:workshop_return:read", label: "Возврат из цеха" },
] as const
/** Of each kind; a work order has fewer. */
const limit = 50

type ListRow = WorkshopIssueListRow & Pick<WorkshopReturnListRow, "returnedById" | "returnedBy">
type Row = ListRow & { route: string; label: string }

/** A column an add-on puts beside the base's: the place of the work, say. */
export interface WorkshopColumn {
  key: string
  label: string
  value: (row: object) => ReactNode
}

function state(row: Row): string {
  if (row.deletionMark) return "Помечен на удаление"
  return row.posted ? "Проведён" : "Не проведён"
}

/** The issues of the work order's goods to the workshop and their returns. */
export function WorkshopDocuments({ id, columns = [] }: { id: string; columns?: WorkshopColumn[] }) {
  const { has } = usePermissions()
  const [rows, setRows] = useState<Row[]>()
  const [more, setMore] = useState(false)
  const [loading, setLoading] = useState(false)
  const [failed, setFailed] = useState(false)
  const request = useRef(0)
  const readable = kinds.filter(kind => has(kind.permission))

  async function load() {
    const current = ++request.current
    setLoading(true)
    setFailed(false)
    try {
      const pages = await Promise.all(readable.map(async ({ route, label }) => {
        const query = buildListQS({ limit, skipCount: true, filter: [{ field: "work_order_id", operator: "eq", value: id }] })
        const page = await apiFetch<CursorListResponse<ListRow>>(`/document/${route}${query}`)
        return { more: page.hasMore, rows: page.items.map(row => ({ ...row, route, label })) }
      }))
      if (current !== request.current) return
      setRows(pages.flatMap(page => page.rows).sort((a, b) => (a.date ?? "").localeCompare(b.date ?? "")))
      setMore(pages.some(page => page.more))
    } catch {
      if (current === request.current) setFailed(true)
    } finally {
      if (current === request.current) setLoading(false)
    }
  }

  if (!readable.length) return null
  return (
    <details className="rounded-md border p-3 text-sm" onToggle={event => {
      if (event.currentTarget.open) void load()
    }}>
      <summary className="cursor-pointer font-medium">Выдача в цех и возврат</summary>
      {!!rows?.length && (
        <Table aria-busy={loading} className="mt-2">
          <TableHeader>
            <TableRow>
              <TableHead>Документ</TableHead><TableHead>Дата</TableHead><TableHead>Склад</TableHead>
              {columns.map(column => <TableHead key={column.key}>{column.label}</TableHead>)}
              <TableHead>Получил или сдал</TableHead><TableHead>Состояние</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map(row => (
              <TableRow key={row.id}>
                <TableCell>
                  <Link className="underline underline-offset-4" href={`${buildEntityUrlByRoute(row.route, "document")}/${row.id}`}>
                    {`${row.label} ${row.number ?? ""}`.trim()}
                  </Link>
                </TableCell>
                <TableCell>{row.date && parseWireDate(row.date)?.toLocaleDateString("ru-RU")}</TableCell>
                <TableCell>{row.warehouse?.name ?? "—"}</TableCell>
                {columns.map(column => <TableCell key={column.key}>{column.value(row) || "—"}</TableCell>)}
                <TableCell>{(row.recipient ?? row.returnedBy)?.name || "—"}</TableCell>
                <TableCell>{state(row)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      <div role="status" className="mt-2">
        {loading ? "Загрузка…" : failed ? "Не удалось загрузить документы"
          : rows && !rows.length ? "По этому наряду в цех ничего не выдавали"
            : more && `Показаны первые ${limit} документов каждого вида`}
      </div>
      <Button type="button" variant="ghost" size="sm" disabled={loading} onClick={() => void load()}>Обновить</Button>
    </details>
  )
}
