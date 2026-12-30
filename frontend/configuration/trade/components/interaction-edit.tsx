"use client"

import { useEffect, useState } from "react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import type { JsonObject } from "@/lib/json-value"
import { isoToLocalInput } from "../lib/resource-schedule"
import { lookup, type Candidate, type Desk, type Edit } from "../lib/interactions"

export const channels: Record<string, string> = { phone: "Звонок", email: "Электронная почта", sms: "SMS" }
export const sources: Record<string, string> = { ...channels, meeting: "Встреча", chat: "Чат" }
export const decisions: Record<string, string> = {
  granted: "Разрешено",
  denied: "Запрещено",
  revoked: "Согласие отозвано",
}
const titles: Record<string, string> = {
  register: "Новое обращение",
  link: "Связать с клиентом",
  person: "Выбрать контактное лицо",
  assign: "Назначить ответственного",
  note: "Добавить заметку",
  plan: "Цель и срок",
  done: "Завершить обращение",
  refused: "Зафиксировать отказ",
  cancelled: "Отменить обращение",
  edit: "Данные для связи",
  prefer: "Предпочтительный канал",
  consent: "Согласие на рассылку",
}

export function Choice({
  name,
  label,
  options,
  initial,
  change,
}: {
  name: string
  label: string
  options: Record<string, string>
  initial?: string
  change?: (v: string) => void
}) {
  return (
    <Field>
      <FieldLabel htmlFor={name}>{label}</FieldLabel>
      <Select name={name} defaultValue={initial} required onValueChange={change}>
        <SelectTrigger id={name}>
          <SelectValue placeholder="Выберите" />
        </SelectTrigger>
        <SelectContent>
          <SelectGroup>
            {Object.entries(options).map(([v, title]) => (
              <SelectItem key={v} value={v}>
                {title}
              </SelectItem>
            ))}
          </SelectGroup>
        </SelectContent>
      </Select>
    </Field>
  )
}

function useCandidates(kind: string, initial: string) {
  const [query, setQuery] = useState(initial)
  const [items, setItems] = useState<Candidate[]>()
  const [error, setError] = useState("")
  useEffect(() => {
    if (!kind || (kind === "counterparty" && !query.trim())) return
    let active = true
    const handle = setTimeout(() => {
      void lookup(kind, query)
        .then((rows) => {
          if (active) setItems(rows)
        })
        .catch(() => {
          if (active) setError("Не удалось загрузить варианты")
        })
    }, 200)
    return () => {
      active = false
      clearTimeout(handle)
    }
  }, [kind, query])
  return {
    items,
    query,
    error,
    search: (q: string) => {
      setItems(undefined)
      setError("")
      setQuery(q)
    },
  }
}

function Picker({ kind, initial }: { kind: string; initial: string }) {
  const { items, query, error, search } = useCandidates(kind, initial)
  const customer = kind === "counterparty"
  const org = kind === "organization"
  const label = customer ? "Клиент" : org ? "Организация" : "Ответственный"
  return (
    <>
      <Field>
        <FieldLabel htmlFor="find">
          {customer ? "Имя, код, ИНН, телефон или почта" : "Поиск по имени или коду"}
        </FieldLabel>
        <Input id="find" value={query} onChange={(e) => search(e.target.value)} />
      </Field>
      {!items && !error && <p role="status">{customer && !query.trim() ? "Введите запрос для поиска" : "Поиск…"}</p>}
      {error && <p role="alert">{error}</p>}
      {items?.length === 0 && <p role="status">Совпадений нет. Измените запрос.</p>}
      {items && items.length > 0 && (
        <Choice
          key={query}
          name={customer ? "customerId" : kind + "Id"}
          label={label}
          initial={org && items.length === 1 ? items[0].id : undefined}
          options={Object.fromEntries(
            items.map((item) => [item.id, [item.name, item.code].filter(Boolean).join(" · ")]),
          )}
        />
      )}
      {customer && (
        <p className="text-sm text-muted-foreground">
          Проверьте код и выберите клиента. Изменить привязку после записи нельзя.
        </p>
      )}
    </>
  )
}

export function InteractionEdit({ desk, edit }: { desk: Desk; edit: Edit }) {
  const { action, contact } = edit
  const row = desk.current
  const register = action === "register"
  const principal = contact?.principal ?? edit.principal ?? false
  const picker = register ? "organization" : action === "assign" ? "employee" : action === "link" ? "counterparty" : ""
  const available = Object.fromEntries(
    Object.entries(channels).filter(([ch]) => (ch === "email" ? contact?.email : contact?.phone)),
  )
  const close = () => desk.dialog()
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) close()
      }}
    >
      <DialogContent className="max-h-[90dvh] overflow-y-auto" onInteractOutside={(e) => e.preventDefault()}>
        <DialogHeader>
          <DialogTitle>{titles[action]}</DialogTitle>
          <DialogDescription>
            {register
              ? "Достаточно сути обращения, имени или данных для связи."
              : contact?.name || row?.customer || row?.caller || row?.phone || "Обращение клиента"}
          </DialogDescription>
        </DialogHeader>
        <form
          onChange={desk.markDirty}
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            const data = new FormData(e.currentTarget)
            const params: JsonObject = {}
            data.forEach((value, k) => {
              params[k] = String(value).trim()
            })
            if (picker && !params[picker === "counterparty" ? "customerId" : picker + "Id"]) {
              e.currentTarget.querySelector<HTMLInputElement>("#find")?.focus()
              return
            }
            if (params.dueAt) params.dueAt = new Date(String(params.dueAt)).toISOString()
            if (params.channel === "none") params.channel = ""
            if (action === "edit") params.principal = principal
            void desk.save(params)
          }}
          onKeyDown={(e) => {
            if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
              e.preventDefault()
              e.stopPropagation()
              e.currentTarget.requestSubmit()
            }
          }}
        >
          <FieldGroup className="gap-3">
            {register && (
              <>
                <Choice name="channel" label="Канал обращения" initial="phone" options={sources} />
                <Field>
                  <FieldLabel htmlFor="subject">Суть обращения</FieldLabel>
                  <Textarea name="subject" id="subject" maxLength={4000} />
                </Field>
              </>
            )}
            {(register || action === "edit") && (
              <>
                {!principal && (
                  <Field>
                    <FieldLabel htmlFor="caller">Имя</FieldLabel>
                    <Input
                      name="caller"
                      id="caller"
                      required={!register}
                      defaultValue={contact?.name}
                      maxLength={200}
                    />
                  </Field>
                )}
                <Field>
                  <FieldLabel htmlFor="phone">Телефон</FieldLabel>
                  <Input
                    id="phone"
                    name="phone"
                    type="tel"
                    defaultValue={contact?.phone ?? (principal ? row?.phone : "")}
                    maxLength={60}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="email">Почта</FieldLabel>
                  <Input
                    id="email"
                    name="email"
                    type={register ? "text" : "email"}
                    defaultValue={contact?.email ?? (principal ? row?.email : "")}
                    maxLength={254}
                  />
                </Field>
                {contact && (
                  <p className="text-sm text-muted-foreground">
                    При замене телефона или почты согласия для изменённых каналов сбросятся.
                  </p>
                )}
              </>
            )}
            {picker && (
              <Picker kind={picker} initial={action === "link" ? row?.phone || row?.email || row?.caller || "" : ""} />
            )}
            {action === "person" && (
              <Choice
                name="contactId"
                label="Контактное лицо"
                options={Object.fromEntries(
                  desk.contacts
                    .filter((c) => !c.principal)
                    .map((c) => [c.id, [c.name, c.phone, c.email].filter(Boolean).join(" · ")]),
                )}
              />
            )}
            {action === "note" && (
              <Field>
                <FieldLabel htmlFor="note">Заметка</FieldLabel>
                <Textarea id="note" name="note" required maxLength={4000} />
              </Field>
            )}
            {action === "plan" && (
              <>
                <Field>
                  <FieldLabel htmlFor="goal">Цель</FieldLabel>
                  <Input name="goal" id="goal" required defaultValue={row?.goal} maxLength={500} />
                </Field>
                <Field>
                  <FieldLabel htmlFor="dueAt">Срок по местному времени</FieldLabel>
                  <Input
                    id="dueAt"
                    type="datetime-local"
                    name="dueAt"
                    defaultValue={
                      row?.dueAt ? isoToLocalInput(row.dueAt, Intl.DateTimeFormat().resolvedOptions().timeZone) : ""
                    }
                    required
                  />
                </Field>
              </>
            )}
            {action === "refused" && (
              <Field>
                <FieldLabel htmlFor="refusal">Причина отказа</FieldLabel>
                <Input id="refusal" name="refusal" required maxLength={500} />
              </Field>
            )}
            {["done", "refused", "cancelled"].includes(action) && (
              <>
                <Field>
                  <FieldLabel htmlFor="result">
                    {action === "cancelled" ? "Комментарий к отмене" : "Результат"}
                  </FieldLabel>
                  <Textarea id="result" name="result" required={action === "done"} maxLength={1000} />
                </Field>
                <p className="text-sm text-muted-foreground">Обращение будет закрыто. История сохранится.</p>
              </>
            )}
            {action === "prefer" && (
              <Choice
                label="Как удобнее связаться"
                name="channel"
                initial={contact?.preferred || "none"}
                options={{ none: "Без предпочтений", ...available }}
              />
            )}
            {action === "consent" && (
              <>
                <Choice label="Канал рассылки" name="channel" options={available} />
                <Choice label="Решение клиента" name="decision" options={decisions} />
              </>
            )}
          </FieldGroup>
          {desk.error && (
            <Alert variant="destructive" role="alert">
              <AlertDescription>{desk.error}</AlertDescription>
            </Alert>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={desk.pending} onClick={close}>
              Назад
            </Button>
            <Button type="submit" disabled={desk.pending}>
              {desk.pending ? "Запись…" : register ? "Зарегистрировать" : action === "link" ? "Связать" : "Записать"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
