"use client"

import { useState } from "react"
import AutoForm, { type DraftActionsContext } from "@/components/shared/auto-form"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { CustomerOrderHistory } from "@/configuration/trade/components/order-state-history"
import { usePermissions } from "@/hooks/use-permissions"
import type { EntityFormProps } from "@/lib/entity-registry"
import { PartDesk } from "./part-pick"

function OrderPicker({ draft, id, busy, dirty, reload, save }: DraftActionsContext) {
  const { has } = usePermissions()
  const [open, setOpen] = useState(false)
  const [writing, setWriting] = useState(false)
  if (draft.workOrderId || draft.posted || draft.deletionMark || !has("processing:part_pick:run") ||
      !has("processing:part_pick:transfer") || !has("document:customer_order:update")) return null
  return <div className="flex items-center gap-2 px-4 py-1">
    {!id || dirty ? <>
      <Button type="button" size="sm" variant="outline" disabled={busy} onClick={save}>Записать для подбора</Button>
      <span className="text-xs text-muted-foreground">Подбор автозапчастей добавит строки к записанному заказу.</span>
    </> : <Dialog open={open} onOpenChange={next => { if (!writing) setOpen(next) }}>
      <DialogTrigger asChild><Button type="button" variant="outline" size="sm" disabled={busy}>Подбор автозапчастей</Button></DialogTrigger>
      <DialogContent className="max-h-[92dvh] w-[96vw] max-w-7xl grid-cols-[minmax(0,1fr)] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Подбор автозапчастей</DialogTitle>
          <DialogDescription>Корзина дополнит заказ № {String(draft.number)}. Уже введённые строки сохранятся.</DialogDescription>
        </DialogHeader>
        <PartDesk order={{ ...draft, id }} onBusy={setWriting} onDone={() => { setOpen(false); reload() }} />
      </DialogContent>
    </Dialog>}
  </div>
}

export default function PartOrder({ entityName, id }: EntityFormProps) {
  return <AutoForm entityName={entityName} id={id} entityType="document" routePrefix="customer-order"
    renderDraftActions={context => <OrderPicker {...context} />}
    appendContent={id && <CustomerOrderHistory id={id} />} />
}
