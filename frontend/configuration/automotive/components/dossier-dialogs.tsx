"use client"

import { useState } from "react"
import { toast } from "sonner"
import { showApiError } from "@/components/shared/show-api-error"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import {
  DOC_KIND_LABELS,
  OWNER_SCOPED_DOC_KINDS,
  saveEquipment,
  saveNextService,
  saveTrustee,
  saveVehicleDocument,
  type InstalledEquipment,
  type Trustee,
  type VehicleDocument,
  type VehicleSummary,
} from "../lib/dossier"
import { completeVehicleService } from "../lib/service-reminders"

export function TrusteeDialog({
  open,
  onOpenChange,
  customerId,
  vehicles,
  initial,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  customerId: string
  vehicles: VehicleSummary[]
  initial?: Trustee
  onSaved: () => void
}) {
  const [fullName, setFullName] = useState(initial?.fullName ?? "")
  const [phone, setPhone] = useState(initial?.phone ?? "")
  const [email, setEmail] = useState(initial?.email ?? "")
  const [relation, setRelation] = useState(initial?.relation ?? "")
  const [authorityDoc, setAuthorityDoc] = useState(initial?.authorityDoc ?? "")
  const [vehicleId, setVehicleId] = useState(initial?.vehicleId ?? "all")
  const [validFrom, setValidFrom] = useState(initial?.validFrom ?? "")
  const [validUntil, setValidUntil] = useState(initial?.validUntil ?? "")
  const [active, setActive] = useState(initial?.active ?? true)
  const [notes, setNotes] = useState(initial?.notes ?? "")
  const [saving, setSaving] = useState(false)

  async function submit() {
    setSaving(true)
    try {
      await saveTrustee({
        customerId,
        ...(initial ? { recordId: initial.id, version: initial.version } : {}),
        ...(vehicleId !== "all" ? { vehicleId } : {}),
        fullName,
        phone,
        email,
        relation,
        authorityDoc,
        ...(validFrom ? { validFrom } : {}),
        ...(validUntil ? { validUntil } : {}),
        active,
        notes,
      })
      toast.success("Доверенное лицо сохранено")
      onOpenChange(false)
      onSaved()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось сохранить доверенное лицо")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!saving) onOpenChange(next) }}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{initial ? "Изменить доверенное лицо" : "Новое доверенное лицо"}</DialogTitle>
          <DialogDescription>Доверенное лицо привязано к владельцу и не передаётся новому собственнику автомобиля.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-3">
          <div className="grid gap-1.5">
            <Label htmlFor="trustee-name">ФИО</Label>
            <Input id="trustee-name" value={fullName} onChange={(e) => setFullName(e.target.value)} disabled={saving} placeholder="Иванов Пётр Сергеевич" />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="trustee-phone">Телефон</Label>
              <Input id="trustee-phone" value={phone} onChange={(e) => setPhone(e.target.value)} disabled={saving} placeholder="+7 900 000-00-00" />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="trustee-email">Почта</Label>
              <Input id="trustee-email" value={email} onChange={(e) => setEmail(e.target.value)} disabled={saving} placeholder="driver@example.com" />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="trustee-relation">Кем приходится</Label>
              <Input id="trustee-relation" value={relation} onChange={(e) => setRelation(e.target.value)} disabled={saving} placeholder="Водитель / представитель" />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="trustee-doc">Доверенность / основание</Label>
              <Input id="trustee-doc" value={authorityDoc} onChange={(e) => setAuthorityDoc(e.target.value)} disabled={saving} placeholder="Доверенность № 12" />
            </div>
          </div>
          {vehicles.length > 0 && (
            <div className="grid gap-1.5">
              <Label htmlFor="trustee-vehicle">Автомобиль</Label>
              <Select value={vehicleId} onValueChange={setVehicleId} disabled={saving}>
                <SelectTrigger id="trustee-vehicle"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">Все автомобили клиента</SelectItem>
                  {vehicles.map((v) => (
                    <SelectItem key={v.id} value={v.id}>{[v.name, v.plate].filter(Boolean).join(" · ")}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          <div className="grid grid-cols-2 gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="trustee-from">Действует с</Label>
              <Input id="trustee-from" type="date" value={validFrom} onChange={(e) => setValidFrom(e.target.value)} disabled={saving} />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="trustee-until">Действует по</Label>
              <Input id="trustee-until" type="date" value={validUntil} onChange={(e) => setValidUntil(e.target.value)} disabled={saving} />
            </div>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="trustee-notes">Примечание</Label>
            <Textarea id="trustee-notes" value={notes} onChange={(e) => setNotes(e.target.value)} disabled={saving} rows={2} />
          </div>
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={active} onCheckedChange={(v) => setActive(v === true)} disabled={saving} />
            Действует
          </label>
        </div>
        <DialogFooter>
          <DialogClose asChild><Button type="button" variant="outline" disabled={saving}>Отмена</Button></DialogClose>
          <Button type="button" disabled={saving || !fullName.trim()} onClick={() => void submit()}>
            {saving ? "Сохраняем…" : "Сохранить"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function VehicleDocumentDialog({
  open,
  onOpenChange,
  vehicles,
  defaultVehicleId,
  initial,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  vehicles: VehicleSummary[]
  defaultVehicleId?: string
  initial?: VehicleDocument
  onSaved: () => void
}) {
  const [vehicleId, setVehicleId] = useState(initial?.vehicleId ?? defaultVehicleId ?? vehicles[0]?.id ?? "")
  const [kind, setKind] = useState(initial?.kind ?? "pts")
  const [number, setNumber] = useState(initial?.number ?? "")
  const [issuer, setIssuer] = useState(initial?.issuer ?? "")
  const [issuedAt, setIssuedAt] = useState(initial?.issuedAt ?? "")
  const [validUntil, setValidUntil] = useState(initial?.validUntil ?? "")
  const [active, setActive] = useState(initial?.active ?? true)
  const [notes, setNotes] = useState(initial?.notes ?? "")
  const [saving, setSaving] = useState(false)

  async function submit() {
    setSaving(true)
    try {
      await saveVehicleDocument({
        vehicleId,
        ...(initial ? { recordId: initial.id, version: initial.version } : {}),
        docKind: kind,
        number,
        issuer,
        ...(issuedAt ? { issuedAt } : {}),
        ...(validUntil ? { validUntil } : {}),
        active,
        notes,
      })
      toast.success("Документ автомобиля сохранён")
      onOpenChange(false)
      onSaved()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось сохранить документ")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!saving) onOpenChange(next) }}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{initial ? "Изменить документ автомобиля" : "Новый документ автомобиля"}</DialogTitle>
          <DialogDescription>
            {OWNER_SCOPED_DOC_KINDS.has(kind)
              ? "СТС, ОСАГО, КАСКО и прочие документы относятся к текущему владельцу и скрываются при смене собственника."
              : "ПТС, диагностическая карта и сервисная книжка остаются с автомобилем при смене собственника."}
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-3">
          {!initial && vehicles.length > 1 && (
            <div className="grid gap-1.5">
              <Label htmlFor="vdoc-vehicle">Автомобиль</Label>
              <Select value={vehicleId} onValueChange={setVehicleId} disabled={saving}>
                <SelectTrigger id="vdoc-vehicle"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {vehicles.map((v) => (
                    <SelectItem key={v.id} value={v.id}>{[v.name, v.plate].filter(Boolean).join(" · ")}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          <div className="grid grid-cols-2 gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="vdoc-kind">Вид документа</Label>
              <Select value={kind} onValueChange={setKind} disabled={saving}>
                <SelectTrigger id="vdoc-kind"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {Object.entries(DOC_KIND_LABELS).map(([k, label]) => (
                    <SelectItem key={k} value={k}>{label}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="vdoc-number">Серия и номер</Label>
              <Input id="vdoc-number" value={number} onChange={(e) => setNumber(e.target.value)} disabled={saving} placeholder="77 УЕ 123456" />
            </div>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="vdoc-issuer">Кем выдан / страховая</Label>
            <Input id="vdoc-issuer" value={issuer} onChange={(e) => setIssuer(e.target.value)} disabled={saving} />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="vdoc-issued">Дата выдачи</Label>
              <Input id="vdoc-issued" type="date" value={issuedAt} onChange={(e) => setIssuedAt(e.target.value)} disabled={saving} />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="vdoc-until">Действует до</Label>
              <Input id="vdoc-until" type="date" value={validUntil} onChange={(e) => setValidUntil(e.target.value)} disabled={saving} />
            </div>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="vdoc-notes">Примечание</Label>
            <Textarea id="vdoc-notes" value={notes} onChange={(e) => setNotes(e.target.value)} disabled={saving} rows={2} />
          </div>
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={active} onCheckedChange={(v) => setActive(v === true)} disabled={saving} />
            Действует
          </label>
        </div>
        <DialogFooter>
          <DialogClose asChild><Button type="button" variant="outline" disabled={saving}>Отмена</Button></DialogClose>
          <Button type="button" disabled={saving || !vehicleId || !number.trim()} onClick={() => void submit()}>
            {saving ? "Сохраняем…" : "Сохранить"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function EquipmentDialog({
  open,
  onOpenChange,
  vehicles,
  defaultVehicleId,
  initial,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  vehicles: VehicleSummary[]
  defaultVehicleId?: string
  initial?: InstalledEquipment
  onSaved: () => void
}) {
  const [vehicleId, setVehicleId] = useState(initial?.vehicleId ?? defaultVehicleId ?? vehicles[0]?.id ?? "")
  const [name, setName] = useState(initial?.name ?? "")
  const [category, setCategory] = useState(initial?.category ?? "")
  const [serialNumber, setSerialNumber] = useState(initial?.serialNumber ?? "")
  const [installedAt, setInstalledAt] = useState(initial?.installedAt ?? "")
  const [warrantyUntil, setWarrantyUntil] = useState(initial?.warrantyUntil ?? "")
  const [active, setActive] = useState(initial?.active ?? true)
  const [notes, setNotes] = useState(initial?.notes ?? "")
  const [saving, setSaving] = useState(false)

  async function submit() {
    setSaving(true)
    try {
      await saveEquipment({
        vehicleId,
        ...(initial ? { recordId: initial.id, version: initial.version } : {}),
        name,
        category,
        serialNumber,
        ...(installedAt ? { installedAt } : {}),
        ...(warrantyUntil ? { warrantyUntil } : {}),
        active,
        notes,
      })
      toast.success("Оборудование сохранено")
      onOpenChange(false)
      onSaved()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось сохранить оборудование")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!saving) onOpenChange(next) }}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{initial ? "Изменить оборудование" : "Добавить оборудование автомобиля"}</DialogTitle>
          <DialogDescription>Установленное оборудование остаётся в досье автомобиля при смене собственника.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-3">
          {!initial && vehicles.length > 1 && (
            <div className="grid gap-1.5">
              <Label htmlFor="eq-vehicle">Автомобиль</Label>
              <Select value={vehicleId} onValueChange={setVehicleId} disabled={saving}>
                <SelectTrigger id="eq-vehicle"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {vehicles.map((v) => (
                    <SelectItem key={v.id} value={v.id}>{[v.name, v.plate].filter(Boolean).join(" · ")}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          <div className="grid gap-1.5">
            <Label htmlFor="eq-name">Наименование</Label>
            <Input id="eq-name" value={name} onChange={(e) => setName(e.target.value)} disabled={saving} placeholder="Сигнализация StarLine S96 / ГБО / Webasto" />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="eq-category">Категория</Label>
              <Input id="eq-category" value={category} onChange={(e) => setCategory(e.target.value)} disabled={saving} placeholder="Охрана / ГБО / Подогрев" />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="eq-serial">Серийный номер</Label>
              <Input id="eq-serial" value={serialNumber} onChange={(e) => setSerialNumber(e.target.value)} disabled={saving} />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="eq-installed">Дата установки</Label>
              <Input id="eq-installed" type="date" value={installedAt} onChange={(e) => setInstalledAt(e.target.value)} disabled={saving} />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="eq-warranty">Гарантия до</Label>
              <Input id="eq-warranty" type="date" value={warrantyUntil} onChange={(e) => setWarrantyUntil(e.target.value)} disabled={saving} />
            </div>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="eq-notes">Примечание</Label>
            <Textarea id="eq-notes" value={notes} onChange={(e) => setNotes(e.target.value)} disabled={saving} rows={2} />
          </div>
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={active} onCheckedChange={(v) => setActive(v === true)} disabled={saving} />
            Установлено на автомобиле
          </label>
        </div>
        <DialogFooter>
          <DialogClose asChild><Button type="button" variant="outline" disabled={saving}>Отмена</Button></DialogClose>
          <Button type="button" disabled={saving || !vehicleId || !name.trim()} onClick={() => void submit()}>
            {saving ? "Сохраняем…" : "Сохранить"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function NextServiceDialog({
  open,
  onOpenChange,
  vehicle,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  vehicle: VehicleSummary
  onSaved: () => void
}) {
  const [warrantyUntil, setWarrantyUntil] = useState(vehicle.warrantyUntil ?? "")
  const [nextServiceDate, setNextServiceDate] = useState(vehicle.nextServiceDate ?? "")
  const [nextServiceMileage, setNextServiceMileage] = useState(vehicle.nextServiceMileage ? String(vehicle.nextServiceMileage) : "")
  const [nextServiceNote, setNextServiceNote] = useState(vehicle.nextServiceNote ?? "")
  const [saving, setSaving] = useState(false)

  async function submit() {
    const parsedMileage = nextServiceMileage.trim() ? Number(nextServiceMileage) : 0
    if (!Number.isInteger(parsedMileage) || parsedMileage < 0) {
      toast.error("Укажите корректный пробег следующего ТО")
      return
    }
    setSaving(true)
    try {
      await saveNextService({
        vehicleId: vehicle.id,
        version: vehicle.version,
        ...(warrantyUntil ? { warrantyUntil } : {}),
        ...(nextServiceDate ? { nextServiceDate } : {}),
        nextServiceMileage: parsedMileage,
        nextServiceNote,
      })
      toast.success("Следующее ТО и гарантия обновлены")
      onOpenChange(false)
      onSaved()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось обновить следующее ТО")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!saving) onOpenChange(next) }}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Следующее ТО и гарантия</DialogTitle>
          <DialogDescription>{[vehicle.name, vehicle.plate, vehicle.vin].filter(Boolean).join(" · ")}</DialogDescription>
        </DialogHeader>
        <div className="grid gap-3">
          <div className="grid grid-cols-2 gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="ns-date">Дата следующего ТО</Label>
              <Input id="ns-date" type="date" value={nextServiceDate} onChange={(e) => setNextServiceDate(e.target.value)} disabled={saving} />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="ns-mileage">Пробег ТО (км)</Label>
              <Input id="ns-mileage" type="number" min={0} value={nextServiceMileage} onChange={(e) => setNextServiceMileage(e.target.value)} disabled={saving} placeholder="60000" />
            </div>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="ns-warranty">Гарантия на автомобиль до</Label>
            <Input id="ns-warranty" type="date" value={warrantyUntil} onChange={(e) => setWarrantyUntil(e.target.value)} disabled={saving} />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="ns-note">Примечание к следующему ТО</Label>
            <Textarea id="ns-note" value={nextServiceNote} onChange={(e) => setNextServiceNote(e.target.value)} disabled={saving} rows={2} placeholder="ТО-60: замена масла, фильтров и свечей" />
          </div>
        </div>
        <DialogFooter>
          <DialogClose asChild><Button type="button" variant="outline" disabled={saving}>Отмена</Button></DialogClose>
          <Button type="button" disabled={saving} onClick={() => void submit()}>
            {saving ? "Сохраняем…" : "Сохранить"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function CompleteServiceDialog({
  open,
  onOpenChange,
  vehicle,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  vehicle: VehicleSummary
  onSaved: () => void
}) {
  const [completedMileage, setCompletedMileage] = useState(vehicle.mileage > 0 ? String(vehicle.mileage) : "")
  const [nextServiceDate, setNextServiceDate] = useState("")
  const [nextServiceMileage, setNextServiceMileage] = useState("")
  const [nextServiceNote, setNextServiceNote] = useState("")
  const [note, setNote] = useState("")
  const [saving, setSaving] = useState(false)

  async function submit() {
    const compKm = completedMileage.trim() ? Number(completedMileage) : 0
    const nextKm = nextServiceMileage.trim() ? Number(nextServiceMileage) : 0
    if (!Number.isInteger(compKm) || compKm < 0) {
      toast.error("Укажите корректный пробег выполненного ТО")
      return
    }
    if (!Number.isInteger(nextKm) || nextKm < 0) {
      toast.error("Укажите корректный пробег следующего ТО")
      return
    }
    setSaving(true)
    try {
      await completeVehicleService({
        vehicleId: vehicle.id,
        ...(compKm > 0 ? { completedMileageKm: compKm } : {}),
        ...(nextServiceDate ? { nextServiceDate } : {}),
        ...(nextKm > 0 ? { nextServiceMileage: nextKm } : {}),
        ...(nextServiceNote.trim() ? { nextServiceNote: nextServiceNote.trim() } : {}),
        ...(note.trim() ? { note: note.trim() } : {}),
      })
      toast.success("Выполнение ТО зафиксировано, цикл напоминаний обновлён")
      onOpenChange(false)
      onSaved()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось отметить выполнение ТО")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!saving) onOpenChange(next) }}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Отметить выполнение ТО</DialogTitle>
          <DialogDescription>
            {[vehicle.name, vehicle.plate, vehicle.vin].filter(Boolean).join(" · ")}. Текущий цикл напоминаний о ТО будет закрыт; при указании новой даты или пробега запустится следующий цикл.
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-3">
          <div className="grid gap-1.5">
            <Label htmlFor="cs-done-mileage">Пробег при прохождении ТО (км)</Label>
            <Input
              id="cs-done-mileage"
              type="number"
              min={0}
              value={completedMileage}
              onChange={(e) => setCompletedMileage(e.target.value)}
              disabled={saving}
              placeholder="60000"
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="cs-next-date">Дата следующего ТО</Label>
              <Input
                id="cs-next-date"
                type="date"
                value={nextServiceDate}
                onChange={(e) => setNextServiceDate(e.target.value)}
                disabled={saving}
              />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="cs-next-mileage">Пробег след. ТО (км)</Label>
              <Input
                id="cs-next-mileage"
                type="number"
                min={0}
                value={nextServiceMileage}
                onChange={(e) => setNextServiceMileage(e.target.value)}
                disabled={saving}
                placeholder="75000"
              />
            </div>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="cs-next-note">Примечание к следующему ТО</Label>
            <Input
              id="cs-next-note"
              value={nextServiceNote}
              onChange={(e) => setNextServiceNote(e.target.value)}
              disabled={saving}
              placeholder="ТО-75: масло, фильтры, тормозная жидкость"
            />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="cs-note">Комментарий о прохождении</Label>
            <Textarea
              id="cs-note"
              value={note}
              onChange={(e) => setNote(e.target.value)}
              disabled={saving}
              rows={2}
              placeholder="Например, пройдено у дилера / подтверждено клиентом"
            />
          </div>
        </div>
        <DialogFooter>
          <DialogClose asChild><Button type="button" variant="outline" disabled={saving}>Отмена</Button></DialogClose>
          <Button type="button" disabled={saving} onClick={() => void submit()}>
            {saving ? "Сохраняем…" : "Подтвердить ТО"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
