"use client"

import { ReferenceField } from "@/components/shared/reference-field"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Field, FieldLabel, FieldGroup } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { usePlanner, type PlannerProps } from "../lib/appointment-planning"
import { formatDateTimeInZone, formatMinutes } from "../lib/service-appointments"

export function VisitPlanner(props: PlannerProps) {
  const { busy, timeZone, visit } = props
  const { form, set, startsAt, data, error, send } = usePlanner(props)
  const stamp = (value: string) => formatDateTimeInZone(value, timeZone)
  return <section className="flex flex-col gap-3 border-t pt-3">
    <FieldGroup className="grid gap-3 sm:grid-cols-2">
      {!visit && <Field>
        <FieldLabel htmlFor="plan-org">Организация</FieldLabel>
        <ReferenceField id="plan-org" apiEndpoint="/catalog/organizations" value={form.organizationId}
          disabled={busy || Boolean(props.source.organizationId && (props.source.workOrderId || props.source.repairRequestId))}
          onChange={organizationId => set({ ...form, organizationId })} />
      </Field>}
      <Field>
        <FieldLabel htmlFor="plan-skill">Специализация поста и механиков</FieldLabel>
        <ReferenceField id="plan-skill" apiEndpoint="/catalog/qualifications" value={form.specializationId}
          disabled={busy} onChange={specializationId => set({ ...form, specializationId })} />
      </Field>
      <Field>
        <FieldLabel htmlFor="plan-start">Не раньше</FieldLabel>
        <Input id="plan-start" type="datetime-local" value={form.startsLocal} disabled={busy}
          onChange={e => set({ ...form, startsLocal: e.target.value })} />
      </Field>
      {([["durationMinutes", "Длительность, мин", 1, 43200], ["days", "Дней поиска", 1, 30],
        ["mechanics", "Механиков одновременно", 1, 10], ["equipment", "Единиц оборудования", 0, 10]] as const)
        .map(([key, label, min, max]) => <Field key={key}>
          <FieldLabel htmlFor={key}>{label}</FieldLabel>
          <Input id={key} type="number" min={min} max={max} value={form[key]} disabled={busy}
            onChange={e => set({ ...form, [key]: Number(e.target.value) })} />
        </Field>)}
      {form.equipment > 0 && <Field>
        <FieldLabel htmlFor="plan-tool">Назначение оборудования</FieldLabel>
        <ReferenceField id="plan-tool" apiEndpoint="/catalog/qualifications" value={form.equipmentSkillId}
          placeholder="Как у поста" disabled={busy} onChange={equipmentSkillId => set({ ...form, equipmentSkillId })} />
      </Field>}
    </FieldGroup>
    <Field orientation="horizontal">
      <Checkbox id="plan-split" checked={form.split} disabled={busy} onCheckedChange={v => set({ ...form, split: v === true })} />
      <FieldLabel htmlFor="plan-split">Разрешить перерывы, несколько дней и смену исполнителей</FieldLabel>
    </Field>
    <Button type="button" disabled={busy || !form.specializationId || (!visit && !form.organizationId) || form.durationMinutes < 1} onClick={() => void send()}>
      {busy ? "Проверяем…" : "Найти варианты"}
    </Button>
    <div aria-live="polite" className="flex flex-col gap-2 text-sm">
      {error && <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert>}
      {data && !data.options.length && <Alert><AlertDescription>
        Общего времени нет. Расширьте период, разрешите перерывы или проверьте смены и допуски ресурсов.
      </AlertDescription></Alert>}
      {data && data.options.length > 0 && <>
        <p>{startsAt && Date.parse(data.options[0].intervals[0].startsAt) > Date.parse(startsAt) && "На выбранное время нет общего окна. "}
          План {formatMinutes(data.durationMinutes)}{data.normMinutes > 0 && " · норматив " + formatMinutes(data.normMinutes)}.
          {visit ? " После подтверждения все прежние интервалы заменятся." : " Время пока свободно и не забронировано."}</p>
        {data.options.map(option => <div key={option.key} className="flex flex-col gap-2 rounded-md border p-3">
          {option.intervals.map(interval => <div key={interval.startsAt}>
            <p className="font-medium tabular-nums">{stamp(interval.startsAt)} – {stamp(interval.endsAt)}</p>
            {(["workplace", "employee", "equipment"] as const).map(kind => {
              const names = interval.team.filter(r => r.kind === kind).map(r => r.name)
              return names.length > 0 && <p key={kind}>
                <span className="text-muted-foreground">{{ workplace: "Пост", employee: "Механики", equipment: "Оборудование" }[kind]} · </span>
                {names.join(", ")}
              </p>
            })}
          </div>)}
          <Button type="button" size="sm" disabled={busy} onClick={() => void send(option.key)}>
            {visit ? "Подтвердить перенос" : "Подтвердить запись"}
          </Button>
        </div>)}
      </>}
    </div>
  </section>
}
