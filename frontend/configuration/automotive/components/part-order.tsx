"use client"

import { ClipboardList, Printer } from "lucide-react"
import { useRouter } from "next/navigation"
import { useState } from "react"
import { toast } from "sonner"
import AutoForm, { type DraftActionsContext } from "@/components/shared/auto-form"
import { showApiError } from "@/components/shared/show-api-error"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { CustomerOrderHistory } from "@/configuration/trade/components/order-state-history"
import { usePermissions } from "@/hooks/use-permissions"
import type { EntityFormProps } from "@/lib/entity-registry"
import { printPage } from "@/lib/print-page"
import { processingValuesKey } from "@/lib/processing-forms"
import { useTabStateStore } from "@/stores/useTabStateStore"
import { ORDER_DESK_KEY, previewOrderLabels } from "../lib/order-desk"
import { PartDesk } from "./part-pick"

const ORDER_DESK_URL = `/processings/${ORDER_DESK_KEY}`

function OrderPicker({ draft, id, busy, dirty, reload, save }: DraftActionsContext) {
  const { has } = usePermissions()
  const router = useRouter()
  const [open, setOpen] = useState(false)
  const [writing, setWriting] = useState(false)
  const [printing, setPrinting] = useState(false)

  if (draft.workOrderId || draft.deletionMark) return null

  const canPick = !draft.posted && has("processing:part_pick:run") &&
    has("processing:part_pick:transfer") && has("document:customer_order:update")
  const canOrderDesk = Boolean(id && draft.posted && has(`processing:${ORDER_DESK_KEY}:run`))

  if (!canPick && !canOrderDesk) return null

  const openOrderDesk = () => {
    if (!id) return
    const tabs = useTabStateStore.getState()
    tabs.clearTab(ORDER_DESK_URL)
    tabs.set(ORDER_DESK_URL, processingValuesKey, { customerOrderId: id })
    router.push(ORDER_DESK_URL)
  }

  const handlePrintLabels = async () => {
    if (!id) return
    setPrinting(true)
    try {
      const res = await previewOrderLabels({ customerOrderId: id })
      if (res.page) {
        printPage(res.page)
      }
      toast.success(res.message)
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось сформировать этикетку заказа")
    } finally {
      setPrinting(false)
    }
  }

  return (
    <div className="flex flex-wrap items-center gap-2 px-4 py-1">
      {canPick && (!id || dirty ? (
        <>
          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={save}>Записать для подбора</Button>
          <span className="text-xs text-muted-foreground">Подбор автозапчастей добавит строки к записанному заказу.</span>
        </>
      ) : (
        <Dialog open={open} onOpenChange={next => { if (!writing) setOpen(next) }}>
          <DialogTrigger asChild><Button type="button" variant="outline" size="sm" disabled={busy}>Подбор автозапчастей</Button></DialogTrigger>
          <DialogContent className="max-h-[92dvh] w-[96vw] max-w-7xl grid-cols-[minmax(0,1fr)] overflow-y-auto">
            <DialogHeader>
              <DialogTitle>Подбор автозапчастей</DialogTitle>
              <DialogDescription>Корзина дополнит заказ № {String(draft.number)}. Уже введённые строки сохранятся.</DialogDescription>
            </DialogHeader>
            <PartDesk order={{ ...draft, id }} onBusy={setWriting} onDone={() => { setOpen(false); reload() }} />
          </DialogContent>
        </Dialog>
      ))}
      {canOrderDesk && (
        <>
          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={openOrderDesk}>
            <ClipboardList data-icon="inline-start" />Стол заказов
          </Button>
          <Button type="button" size="sm" variant="outline" disabled={busy || printing} onClick={() => void handlePrintLabels()}>
            <Printer data-icon="inline-start" />Этикетка заказа
          </Button>
        </>
      )}
    </div>
  )
}

export default function PartOrder({ entityName, id }: EntityFormProps) {
  return <AutoForm entityName={entityName} id={id} entityType="document" routePrefix="customer-order"
    renderDraftActions={context => <OrderPicker {...context} />}
    appendContent={id && <CustomerOrderHistory id={id} />} />
}
