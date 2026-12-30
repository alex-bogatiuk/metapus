"use client"

import Link from "next/link"
import { useRouter } from "next/navigation"
import { useState } from "react"
import useSWR from "swr"
import { ClipboardList, FolderOpen } from "lucide-react"
import { toast } from "sonner"
import { showApiError } from "@/components/shared/show-api-error"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import type { InteractionActionsProps } from "@/configuration/trade/lib/interactions"
import { usePermissions } from "@/hooks/use-permissions"
import { getSessionGeneration } from "@/lib/auth-scope"
import { invalidateListPage } from "@/lib/entity-list-cache"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import {
  CLIENT_DOSSIER_KEY,
  createRequestFromEvent,
  fetchEventTransition,
  type EventTransitionStatus,
} from "../lib/dossier"

const requestPath = (id?: string) => buildEntityUrlByRoute("repair-request", "document", id)

/** Contributes automotive actions (dossier link and transition to repair request) to trade's interaction card. */
export function AutomotiveInteractionActions({ event, contacts, reload }: InteractionActionsProps) {
  const { has } = usePermissions()
  const canDossier = has(`processing:${CLIENT_DOSSIER_KEY}:run`)
  const { data: status, mutate } = useSWR(
    canDossier ? [getSessionGeneration(), CLIENT_DOSSIER_KEY, "event_status", event.id, event.version] : null,
    () => fetchEventTransition(event.id),
    { shouldRetryOnError: false },
  )
  const [open, setOpen] = useState(false)

  if (!canDossier) return null

  const preferredPhone =
    event.phone ||
    contacts.find((c) => c.id === event.contactId)?.phone ||
    contacts.find((c) => c.principal)?.phone ||
    ""

  return (
    <>
      {event.customerId && (
        <Button asChild variant="outline">
          <Link href={`/processings/${CLIENT_DOSSIER_KEY}?customer=${event.customerId}`}>
            <FolderOpen data-icon="inline-start" />
            Досье клиента
          </Link>
        </Button>
      )}
      {status?.repairRequestId ? (
        <Button asChild variant="secondary">
          <Link href={requestPath(status.repairRequestId)}>
            <ClipboardList data-icon="inline-start" />
            Открыть заявку № {status.repairRequest}
          </Link>
        </Button>
      ) : status?.alreadyLinked ? (
        <Badge variant="secondary">Заявка оформлена</Badge>
      ) : status?.canCreate ? (
        <Button type="button" onClick={() => setOpen(true)}>
          <ClipboardList data-icon="inline-start" />
          Оформить заявку на ремонт
        </Button>
      ) : null}

      {open && status && (
        <CreateRequestDialog
          status={status}
          defaultPhone={preferredPhone}
          onClose={() => setOpen(false)}
          onCreated={() => {
            setOpen(false)
            void mutate()
            reload()
          }}
        />
      )}
    </>
  )
}

function CreateRequestDialog({
  status,
  defaultPhone,
  onClose,
  onCreated,
}: {
  status: EventTransitionStatus
  defaultPhone: string
  onClose: () => void
  onCreated: () => void
}) {
  const router = useRouter()
  const firstCar = status.vehicles[0]
  const [vehicleId, setVehicleId] = useState(firstCar?.id ?? "none")
  const [clientName, setClientName] = useState(status.clientName || "")
  const [phone, setPhone] = useState(status.phone || defaultPhone || "")
  const [model, setModel] = useState(firstCar?.name ?? "")
  const [vin, setVin] = useState(firstCar?.vin ?? "")
  const [complaint, setComplaint] = useState(status.subject || "")
  const [submitting, setSubmitting] = useState(false)

  function onSelectVehicle(next: string) {
    setVehicleId(next)
    const car = status.vehicles.find((v) => v.id === next)
    if (car) {
      setModel(car.name)
      setVin(car.vin)
    }
  }

  async function submit() {
    setSubmitting(true)
    try {
      const created = await createRequestFromEvent({
        eventId: status.eventId,
        clientName,
        phone,
        model,
        ...(vin.trim() ? { vin: vin.trim() } : {}),
        ...(vehicleId !== "none" ? { vehicleId } : {}),
        ...(status.advisorId ? { advisorId: status.advisorId } : {}),
        ...(complaint.trim() ? { complaint: complaint.trim() } : {}),
      })
      invalidateListPage(requestPath())
      toast.success(created.number ? `Оформлена заявка на ремонт № ${created.number}` : "Заявка на ремонт оформлена")
      onCreated()
      router.push(requestPath(created.id))
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось оформить заявку на ремонт")
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open onOpenChange={(next) => { if (!next && !submitting) onClose() }}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Оформить заявку на ремонт из обращения</DialogTitle>
          <DialogDescription>Данные обращения перейдут в новую заявку на ремонт. Связь с обращением сохранится.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-3">
          {status.vehicles.length > 0 && (
            <div className="grid gap-1.5">
              <Label htmlFor="ev-req-vehicle">Автомобиль клиента</Label>
              <Select value={vehicleId} onValueChange={onSelectVehicle} disabled={submitting}>
                <SelectTrigger id="ev-req-vehicle"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">Ввести марку и модель вручную</SelectItem>
                  {status.vehicles.map((v) => (
                    <SelectItem key={v.id} value={v.id}>
                      {[v.name, v.plate, v.vin].filter(Boolean).join(" · ")}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          <div className="grid grid-cols-2 gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="ev-req-client">Имя клиента</Label>
              <Input id="ev-req-client" value={clientName} onChange={(e) => setClientName(e.target.value)} disabled={submitting} />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="ev-req-phone">Телефон</Label>
              <Input id="ev-req-phone" value={phone} onChange={(e) => setPhone(e.target.value)} disabled={submitting} />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="ev-req-model">Марка и модель</Label>
              <Input id="ev-req-model" value={model} onChange={(e) => setModel(e.target.value)} disabled={submitting} placeholder="Volkswagen Golf VII" />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="ev-req-vin">VIN или его часть</Label>
              <Input id="ev-req-vin" value={vin} onChange={(e) => setVin(e.target.value)} disabled={submitting} placeholder="Необязательно" />
            </div>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="ev-req-complaint">Причина обращения</Label>
            <Textarea id="ev-req-complaint" value={complaint} onChange={(e) => setComplaint(e.target.value)} disabled={submitting} rows={3} />
          </div>
        </div>
        <DialogFooter>
          <DialogClose asChild><Button type="button" variant="outline" disabled={submitting}>Отмена</Button></DialogClose>
          <Button type="button" disabled={submitting || !clientName.trim() || !phone.trim() || !model.trim()} onClick={() => void submit()}>
            {submitting ? "Оформляем…" : "Создать заявку"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
