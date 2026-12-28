"use client"

import { Printer } from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"
import { showApiError } from "@/components/shared/show-api-error"
import { Button } from "@/components/ui/button"
import { ReceiptLabels } from "@/configuration/trade/components/print-labels"
import { usePermissions } from "@/hooks/use-permissions"
import { printPage } from "@/lib/print-page"
import { ORDER_DESK_KEY, previewOrderLabels } from "../lib/order-desk"

/** Shows trade's accepted item labels button alongside customer-order labels for the receipt. */
export function ReceiptOrderLabels({ id }: { id: string }) {
  const { has } = usePermissions()
  const [loading, setLoading] = useState(false)

  const handleOrderLabels = async () => {
    setLoading(true)
    try {
      const res = await previewOrderLabels({ receiptId: id })
      if (res.page) {
        printPage(res.page)
      }
      toast.success(res.message)
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось сформировать этикетки заказов")
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      <ReceiptLabels id={id} />
      {has(`processing:${ORDER_DESK_KEY}:run`) && (
        <Button type="button" variant="outline" size="sm" disabled={loading} onClick={() => void handleOrderLabels()}>
          <Printer data-icon="inline-start" />Этикетки под заказы
        </Button>
      )}
    </div>
  )
}
