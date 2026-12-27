"use client"

import { useState } from "react"
import useSWR from "swr"
import { z } from "zod"
import AutoForm, { type DocumentActionsContext } from "@/components/shared/auto-form"
import { LoadError } from "@/components/shared/load-error"
import { showApiError } from "@/components/shared/show-api-error"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { usePermissions } from "@/hooks/use-permissions"
import { processingsApi } from "@/lib/api/processings"
import { assertCurrentSession, getSessionGeneration } from "@/lib/auth-scope"
import type { EntityFormProps } from "@/lib/entity-registry"
import { optionState } from "@/lib/option-access"
import { printPage } from "@/lib/print-page"
import { useOptionAccess } from "@/stores/useOptionsStore"
import { DamageScheme } from "./damage-scheme"

const processing = "inspection_revisions"
const revisions = z.object({ rows: z.array(z.object({
  revision: z.number(), code: z.string(), signedAt: z.string().datetime({ offset: true }), signedBy: z.string(), files: z.number(),
})) })

export default function VehicleInspectionForm({ entityName, id }: EntityFormProps) {
  const { has } = usePermissions()
  const enabled = optionState("auto_service", useOptionAccess()) === "enabled"
  return (
    <AutoForm entityName={entityName} id={id} entityType="document" routePrefix="vehicle-inspection" readOnly={!enabled}
      renderPart={(part, context) => part.name === "damages" && <DamageScheme part={part} {...context} />}
      renderDocumentActions={context => {
        const signed = Number(context.saved.revision) > 0
        const changing = signed && context.saved.posted !== true
        if (!signed && context.saved.posted !== true) {
          return <Bar>Проведите акт, чтобы подписать его, затем распечатайте и приложите подписанный скан.</Bar>
        }
        return (
          <Bar>
            <span>{changing ? `Подписана редакция ${context.saved.revision}. Изменения войдут в следующую после проведения.`
              : `Подписана редакция ${context.saved.revision}. Её файлы удалить нельзя.`}</span>
            {has(`processing:${processing}:run`) && <Revisions key={String(context.saved.version)} {...context} />}
          </Bar>
        )
      }}
    />
  )
}

function Bar({ children }: { children: React.ReactNode }) {
  return <div className="flex shrink-0 flex-wrap items-center gap-2 border-b bg-muted/30 px-6 py-2 text-sm text-muted-foreground">{children}</div>
}

function Revisions({ id, saved }: DocumentActionsContext) {
  const [open, setOpen] = useState(false)
  const [printing, setPrinting] = useState<number | null>(null)
  const { data, error, mutate } = useSWR(open ? [getSessionGeneration(), processing, id, saved.version] : null,
    async () => revisions.parse((await processingsApi.preview(processing, "list", { inspectionId: id })).data), { shouldRetryOnError: false })

  async function print(revision: number) {
    const generation = getSessionGeneration()
    setPrinting(revision)
    try {
      const { page } = await processingsApi.preview(processing, "print", { inspectionId: id, revision })
      assertCurrentSession(generation)
      if (page) printPage(page)
    } catch (reason) {
      showApiError(reason instanceof Error ? reason : null, "Не удалось открыть редакцию акта")
    } finally {
      setPrinting(null)
    }
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild><Button type="button" size="sm" variant="outline">Подписанные редакции</Button></DialogTrigger>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>Подписанные редакции акта № {String(saved.number)}</DialogTitle>
          <DialogDescription>Каждая печатается такой, какой её подписали, вместе с фотографиями. Код на бумаге совпадает с кодом редакции.</DialogDescription>
        </DialogHeader>
        {error ? <LoadError message="Не удалось загрузить редакции." retry={async () => { await mutate() }} />
          : !data ? <p role="status" className="text-sm text-muted-foreground">Загрузка…</p>
          : <div className="max-h-[55vh] overflow-auto"><Table>
            <TableHeader><TableRow>
              <TableHead>Редакция</TableHead><TableHead>Код</TableHead><TableHead>Проведена</TableHead><TableHead>Кто провёл</TableHead><TableHead className="text-right">Файлы</TableHead><TableHead />
            </TableRow></TableHeader>
            <TableBody>{data.rows.map(row => (
              <TableRow key={row.revision}>
                <TableCell>{row.revision}</TableCell><TableCell className="font-mono">{row.code}</TableCell>
                <TableCell>{new Date(row.signedAt).toLocaleString("ru-RU")}</TableCell><TableCell>{row.signedBy || "—"}</TableCell>
                <TableCell className="text-right tabular-nums">{row.files}</TableCell>
                <TableCell><Button type="button" size="sm" variant="outline" disabled={printing !== null} aria-label={`Печать редакции ${row.revision}`}
                  onClick={() => void print(row.revision)}>{printing === row.revision ? "Готовим…" : "Печать"}</Button></TableCell>
              </TableRow>
            ))}</TableBody>
          </Table></div>}
      </DialogContent>
    </Dialog>
  )
}
