"use client"

import { useState } from "react"
import type { AutoFormPartContext } from "@/components/shared/auto-form"
import { Button } from "@/components/ui/button"
import type { MetadataTablePart } from "@/lib/schemas/metadata"
import { newRowKey, ROW_KEY } from "@/lib/table-part-rows"
import { cn } from "@/lib/utils"
import scheme from "../lib/vehicle-scheme.json"

const RADIUS = 14

/** The numbers of a zone's damages stand side by side in its centre, as on the printed act. */
function marks(points: number[][], count: number) {
  const x = points.reduce((sum, p) => sum + p[0], 0) / points.length
  const y = points.reduce((sum, p) => sum + p[1], 0) / points.length
  return Array.from({ length: count }, (_, i) => [x + (2 * i - count + 1) * RADIUS, y])
}

/** The car seen from above and from both sides: choose a place, then the kind of damage. */
export function DamageScheme({ part, rows, append }: AutoFormPartContext & { part: MetadataTablePart }) {
  const [zone, setZone] = useState<string | null>(null)
  const kinds = part.columns.find(column => column.name === "kind")?.enumValues ?? []
  const numbers = Map.groupBy(rows.map((row, i) => ({ zone: row.zone, number: i + 1 })), row => row.zone)
  const chosen = scheme.zones.find(item => item.key === zone)

  function add(kind: string) {
    if (!append || !zone) return
    append([{ [ROW_KEY]: newRowKey(), zone, kind, description: "" }])
    setZone(null)
  }

  return (
    <section aria-label="Схема повреждений" className="max-w-2xl space-y-2">
      <svg viewBox={`0 0 ${scheme.width} ${scheme.height}`} className="w-full select-none" role="group" aria-label="Схема автомобиля">
        {scheme.zones.map(item => {
          const own = numbers.get(item.key)?.map(row => row.number) ?? []
          const label = item.label + (own.length ? `, повреждения: ${own.join(", ")}` : "")
          return (
            <polygon key={item.key} points={item.points.map(p => p.join(",")).join(" ")} strokeWidth={zone === item.key ? 4 : 1.5}
              className={cn("stroke-muted-foreground outline-none", own.length ? "fill-destructive/20" : "glass" in item && item.glass ? "fill-info/15" : "fill-muted",
                append && "cursor-pointer hover:fill-primary/20 focus-visible:stroke-ring focus-visible:[stroke-width:4]", zone === item.key && "fill-primary/25 stroke-primary")}
              {...(append ? {
                role: "button", tabIndex: 0, "aria-label": label, "aria-pressed": zone === item.key,
                onClick: () => setZone(item.key),
                onKeyDown: (event: React.KeyboardEvent) => {
                  if (event.key !== "Enter" && event.key !== " ") return
                  event.preventDefault()
                  setZone(item.key)
                },
              } : { role: "img", "aria-label": label })}><title>{label}</title></polygon>
          )
        })}
        <g className="pointer-events-none" aria-hidden textAnchor="middle">
          {scheme.labels.map(label => <text key={label.text} x={label.at[0]} y={label.at[1]} className="fill-muted-foreground text-[15px]">{label.text}</text>)}
          {scheme.zones.flatMap(item => {
            const own = numbers.get(item.key) ?? []
            return marks(item.points, own.length).map(([x, y], i) => (
              <g key={own[i].number}>
                <circle cx={x} cy={y} r={RADIUS - 1} className="fill-destructive" />
                <text x={x} y={y + 5} className="fill-white text-[15px] font-bold">{own[i].number}</text>
              </g>
            ))
          })}
        </g>
      </svg>
      {append && (
        <div role="group" aria-label="Вид повреждения" className="flex min-h-8 flex-wrap items-center gap-2 text-sm">
          {chosen ? <>
            <span role="status" className="font-medium">{chosen.label}:</span>
            {kinds.map(kind => <Button key={kind.value} type="button" size="sm" variant="outline" onClick={() => add(kind.value)}>{kind.label}</Button>)}
            <Button type="button" size="sm" variant="ghost" onClick={() => setZone(null)}>Отмена</Button>
          </> : <span role="status" className="text-muted-foreground">Выберите на схеме повреждённое место.</span>}
        </div>
      )}
    </section>
  )
}
