import type { ComponentType } from "react"
import { useEffect, useRef, useState } from "react"
import { useSearchParams } from "next/navigation"
import { ApiError } from "@/lib/api/core"
import { useLatestRequest } from "@/hooks/useLatestRequest"
import { useTabDirty } from "@/hooks/useTabDirty"
import { z } from "zod"
import { toast } from "sonner"
import { processingsApi } from "@/lib/api/processings"
import type { JsonObject } from "@/lib/json-value"

const key = "customer_events"
const text = z.string()
const history = z.array(z.object({ at: text, actor: text, action: text, detail: text }))
const event = z.object({
  id: text,
  version: z.number(),
  organizationId: text,
  organization: text,
  createdAt: text,
  customerId: text.nullish(),
  employeeId: text.nullish(),
  contactId: text.nullish(),
  customer: text,
  employee: text,
  person: text,
  channel: text,
  caller: text,
  phone: text,
  email: text,
  subject: text,
  goal: text,
  dueAt: text.nullish(),
  history,
  state: z.enum(["open", "done", "cancelled", "refused"]),
  result: text,
  refusal: text,
})
const contact = z.object({
  id: text,
  version: z.number(),
  customerId: text,
  organizationId: text,
  principal: z.boolean(),
  name: text,
  phone: text,
  email: text,
  preferred: text,
  phoneConsent: text,
  emailConsent: text,
  smsConsent: text,
  history,
})
const list = z.object({ items: z.array(event), next: text.nullish() })
const candidates = z.array(z.object({ id: text, name: text, code: text }))
export type Interaction = z.infer<typeof event>
export type Contact = z.infer<typeof contact>
export type Candidate = z.infer<typeof candidates>[number]
export type Edit = { action: string; contact?: Contact; principal?: boolean }

function message(error: Error) {
  return error instanceof z.ZodError ? "Сервер вернул неполные данные" : error.message
}

export async function lookup(action: string, query: string) {
  const res = await processingsApi.preview(key, "find", { action, query })
  return candidates.parse(res.data)
}

export function useInteractions(canContact: boolean, initialFilter: string, onFilter: (filter: string) => void) {
  // Only non-sensitive list state belongs in browser history. In particular
  // a telephone number or a name must not travel in a URL or a referrer.
  const url = useSearchParams()
  const filter = url.get("state") ?? initialFilter
  const selected = url.get("event") ?? ""
  function navigate(state: string, event: string) {
    const next = new URL(window.location.href)
    next.searchParams.set("state", state)
    if (event) next.searchParams.set("event", event)
    else next.searchParams.delete("event")
    window.history.pushState(null, "", next)
  }
  const setSelected = (id: string) => navigate(filter, id)
  const [query, setQuery] = useState("")
  const [before, setBefore] = useState("")
  const [customer, setCustomer] = useState<{ id: string; name: string }>()
  const [page, setPage] = useState<z.infer<typeof list>>()
  const [current, setCurrent] = useState<Interaction>()
  const [contacts, setContacts] = useState<Contact[]>([])
  const [edit, setEdit] = useState<Edit>()
  const [error, setError] = useState("")
  const [pending, setPending] = useState(false)
  const [loading, setLoading] = useState(true)
  const [revision, refresh] = useState(0)
  const lock = useRef(false)
  const { markDirty, markClean } = useTabDirty()
  const requests = useLatestRequest()
  const [now, setNow] = useState(Date.now)
  // Browser history can change the active record behind a modal. Never
  // submit one customer's draft against a different record or version.
  useEffect(() => {
    if (!edit) return
    const dismiss = () => {
      setEdit(undefined)
      markClean()
    }
    window.addEventListener("popstate", dismiss)
    return () => window.removeEventListener("popstate", dismiss)
  }, [edit, markClean])

  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 30000)
    return () => clearInterval(timer)
  }, [])

  useEffect(() => {
    const active = requests.begin()
    async function read() {
      setLoading(true)
      setError("")
      setCurrent(undefined)
      setContacts([])
      setPage(undefined)
      if (selected) {
        const res = await processingsApi.preview(key, "open", { eventId: selected })
        const row = event.parse(res.data)
        if (!active()) return
        setCurrent(row)
        if (row.customerId && canContact) {
          const result = await processingsApi.preview(key, "contacts", {
            organizationId: row.organizationId,
            customerId: row.customerId,
          })
          if (active()) setContacts(z.array(contact).parse(result.data))
        }
      } else {
        const res = await processingsApi.preview(key, "list", {
          filter,
          query,
          ...(before && { before }),
          ...(customer && { customerId: customer.id }),
        })
        if (active()) setPage(list.parse(res.data))
      }
    }
    void read()
      .catch((e: Error) => {
        if (active()) setError(message(e))
      })
      .finally(() => {
        if (active()) setLoading(false)
      })
    return requests.invalidate
  }, [selected, filter, before, query, customer, revision, canContact, requests])

  function search(next: string, q: string, person?: typeof customer) {
    setBefore("")
    navigate(next, "")
    onFilter(next)
    setQuery(q)
    setCustomer(person)
    refresh((n) => n + 1)
  }

  async function save(params: JsonObject) {
    if (!edit || lock.current) return
    const { action, contact: person } = edit
    const addressBook = ["edit", "consent", "prefer"].includes(action)
    const command = action === "register" ? action : addressBook ? "contacts" : "change"
    let body: JsonObject = params
    if (addressBook && current?.customerId) {
      body = {
        ...params,
        action,
        organizationId: current.organizationId,
        customerId: current.customerId,
        ...(person && { contactId: person.id, version: person.version }),
      }
    } else if (command === "change" && current) {
      body = { ...params, eventId: current.id, version: current.version, action }
    }
    const active = requests.capture()
    lock.current = true
    setPending(true)
    setError("")
    try {
      const res = await processingsApi.run(key, command, body)
      if (!active()) return
      markClean()
      const receipt = z.object({ id: text }).parse(res.result?.data)
      setEdit(undefined)
      if (command === "register") setSelected(receipt.id)
      refresh((n) => n + 1)
      toast.success(res.result?.message || "Записано", { id: key })
    } catch (e) {
      if (!active()) return
      if (e instanceof ApiError && (e.status === 403 || e.status === 401)) {
        setCurrent(undefined)
        setPage(undefined)
        setContacts([])
        setEdit(undefined)
        markClean()
      }
      setError(
        e instanceof ApiError && e.status === 409
          ? "Запись изменилась. Скопируйте введённый текст и обновите обращение."
          : e instanceof Error
            ? message(e)
            : "Не удалось записать изменения",
      )
    } finally {
      lock.current = false
      setPending(false)
    }
  }

  return {
    now,
    markDirty,
    filter,
    query,
    customer,
    selected,
    current,
    page,
    contacts,
    edit,
    error,
    loading,
    pending,
    search,
    save,
    select: setSelected,
    next: setBefore,
    before,
    reload: () => refresh((n) => n + 1),
    dialog: (value?: Edit) => {
      if (!lock.current) {
        markClean()
        setError("")
        setEdit(value)
      }
    },
  }
}
export type Desk = ReturnType<typeof useInteractions>

export interface InteractionActionsProps {
  event: Interaction
  contacts: Contact[]
  reload: () => void
}

const extraActions: ComponentType<InteractionActionsProps>[] = []

/** Allows an add-on to contribute domain-specific actions to an interaction card. */
export function registerInteractionActions(component: ComponentType<InteractionActionsProps>) {
  if (!extraActions.includes(component)) extraActions.push(component)
}

export function interactionActions(): readonly ComponentType<InteractionActionsProps>[] {
  return extraActions
}
