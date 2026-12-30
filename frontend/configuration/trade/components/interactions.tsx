"use client"

import { RefreshCw, Plus, ArrowLeft } from "lucide-react"
import { ProcessingToolbar, ToolbarField } from "@/components/shared/processing-toolbar"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Empty, EmptyHeader, EmptyTitle, EmptyDescription } from "@/components/ui/empty"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import { interactionActions, useInteractions, type Desk, type Interaction } from "../lib/interactions"
import { channels, decisions, InteractionEdit, sources } from "./interaction-edit"

const states = { open: "В работе", done: "Завершено", refused: "Отказ", cancelled: "Отменено" }
const filters = { queue: "Без ответственного", all: "Все обращения", ...states, open: "Все открытые" }
const actions: Record<string, string> = {
  register: "Регистрация",
  link: "Клиент привязан",
  assign: "Назначен ответственный",
  plan: "Цель и срок",
  person: "Выбрано контактное лицо",
  note: "Заметка",
  done: "Завершено",
  refused: "Отказ",
  cancelled: "Отменено",
  edit: "Записаны контактные данные",
  prefer: "Предпочтительный канал",
  consent: "Согласие на рассылку",
}
const date = (value: string) => new Date(value).toLocaleString("ru-RU", { dateStyle: "short", timeStyle: "short" })
const title = (e: Interaction) => e.customer || e.caller || e.phone || e.email || "Клиент не указан"

function Status({ row }: { row: Interaction }) {
  const queue = row.state === "open" && !row.employee
  return <Badge variant={queue ? "outline" : "secondary"}>{queue ? "Без ответственного" : states[row.state]}</Badge>
}

function Deadline({ row, now }: { row: Interaction; now: number }) {
  if (!row.dueAt) return null
  return (
    <span className="tabular-nums">
      {row.state === "open" && Date.parse(row.dueAt) < now && <Badge variant="destructive">Просрочено</Badge>}{" "}
      {date(row.dueAt)}
    </span>
  )
}

function Timeline({ items }: { items: Interaction["history"] }) {
  return (
    <ol className="flex flex-col gap-2 text-sm">
      {items.map(({ at, action, detail, actor }, index) => {
        const [ch, decision] = detail.split(" ")
        const atIndex = detail.lastIndexOf(" · ")
        const info =
          action === "plan" && atIndex >= 0
            ? detail.slice(0, atIndex) + " · " + date(detail.slice(atIndex + 3))
            : action === "consent"
              ? channels[ch] + " · " + decisions[decision]
              : action === "prefer"
                ? channels[ch] || "Без предпочтений"
                : detail
        return (
          <li key={at + index} className="border-l pl-3 wrap-anywhere">
            <time title={"Автор " + actor} className="text-muted-foreground">
              {date(at)}
            </time>{" "}
            · <strong>{actions[action]}</strong>
            {info && <p className="whitespace-pre-wrap">{info}</p>}
          </li>
        )
      })}
    </ol>
  )
}

function Contacts({ desk, row, change }: { desk: Desk; row: Interaction; change: boolean }) {
  return (
    <section className="flex min-w-0 flex-col gap-3 rounded-lg border p-4">
      <h3 className="font-semibold">Контакты и согласия</h3>
      <p className="text-sm text-muted-foreground">
        Предпочтение не даёт разрешения на рассылку. Без явного согласия рассылка запрещена.
      </p>
      <div className="flex flex-wrap gap-2">
        {!desk.contacts.some((c) => c.principal) && (
          <Button variant="outline" onClick={() => desk.dialog({ action: "edit", principal: true })}>
            Связь с клиентом
          </Button>
        )}
        <Button variant="outline" onClick={() => desk.dialog({ action: "edit" })}>
          Добавить контактное лицо
        </Button>
        {change && desk.contacts.some((c) => !c.principal) && (
          <Button variant="outline" onClick={() => desk.dialog({ action: "person" })}>
            Выбрать для обращения
          </Button>
        )}
      </div>
      {desk.contacts.map((c) => (
        <div key={c.id} className="flex flex-col gap-2 border-t pt-3 text-sm wrap-anywhere">
          <strong>
            {c.principal ? row.customer : c.name} {c.id === row.contactId && <Badge>В обращении</Badge>}
          </strong>
          <p>{[c.phone, c.email].filter(Boolean).join(" · ")}</p>
          <p>Предпочтение · {channels[c.preferred] || "Не указано"}</p>
          <dl className="grid grid-cols-2 gap-1">
            {Object.entries({ phone: c.phoneConsent, email: c.emailConsent, sms: c.smsConsent }).map(([ch, value]) => (
              <div className="contents" key={ch}>
                <dt>{channels[ch]}</dt>
                <dd>{decisions[value] || "Нет разрешения"}</dd>
              </div>
            ))}
          </dl>
          <div className="flex flex-wrap gap-1">
            <Button size="sm" variant="outline" onClick={() => desk.dialog({ action: "edit", contact: c })}>
              Изменить
            </Button>
            {(c.phone || c.email) && (
              <>
                <Button size="sm" variant="outline" onClick={() => desk.dialog({ action: "prefer", contact: c })}>
                  Предпочтение
                </Button>
                <Button size="sm" variant="outline" onClick={() => desk.dialog({ action: "consent", contact: c })}>
                  Изменить согласие
                </Button>
              </>
            )}
          </div>
          {c.history.length > 0 && (
            <details>
              <summary className="cursor-pointer">Изменения контакта</summary>
              <Timeline items={c.history} />
            </details>
          )}
        </div>
      ))}
    </section>
  )
}

function Detail({ desk, row, change, contacts }: { desk: Desk; row: Interaction; change: boolean; contacts: boolean }) {
  const action = (name: string) => () => desk.dialog({ action: name })
  return (
    <div className="grid items-start gap-4 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
      <section className="flex min-w-0 flex-col gap-3 rounded-lg border p-4 text-sm wrap-anywhere">
        <div className="flex flex-wrap items-center gap-2">
          <Status row={row} />
          {date(row.createdAt)} · {row.organization} · {sources[row.channel]}
        </div>
        <h2 className="text-lg font-semibold">{title(row)}</h2>
        <p>{[row.caller, row.phone, row.email].filter(Boolean).join(" · ")}</p>
        {row.person && <p>Контактное лицо · {row.person}</p>}
        {row.subject && <p className="whitespace-pre-wrap">{row.subject}</p>}
        <div className="flex flex-wrap gap-2">
          {!row.customerId && change && (
            <Button variant="outline" onClick={action("link")}>
              Связать с клиентом
            </Button>
          )}
          {row.customerId && (
            <Button
              variant="outline"
              onClick={() => desk.search("", "", { id: row.customerId ?? "", name: row.customer })}
            >
              Все обращения клиента
            </Button>
          )}
          {change && (
            <Button variant="outline" onClick={action("note")}>
              Добавить заметку
            </Button>
          )}
          {interactionActions().map((ActionComponent, idx) => (
            <ActionComponent key={idx} event={row} contacts={desk.contacts} reload={desk.reload} />
          ))}
        </div>
        <p>Ответственный · {row.employee || "Не назначен"}</p>
        {row.goal && (
          <p>
            {row.goal} · <Deadline row={row} now={desk.now} />
          </p>
        )}
        {row.result && <p>Результат · {row.result}</p>}
        {row.refusal && <p>Причина отказа · {row.refusal}</p>}
        {change && row.state === "open" && (
          <div className="flex flex-wrap gap-2">
            <Button variant={row.employee ? "outline" : "default"} onClick={action("assign")}>
              {row.employee ? "Сменить ответственного" : "Назначить ответственного"}
            </Button>
            <Button variant="outline" onClick={action("plan")}>
              Цель и срок
            </Button>
            {row.employee && (
              <>
                <Button onClick={action("done")}>Завершить</Button>
                <Button variant="outline" onClick={action("refused")}>
                  Отказ клиента
                </Button>
              </>
            )}
            <Button variant="ghost" onClick={action("cancelled")}>
              Отменить обращение
            </Button>
          </div>
        )}
        {row.history.length > 0 && (
          <>
            <h3 className="border-t pt-3 font-semibold">История обращения</h3>
            <Timeline items={row.history} />
          </>
        )}
      </section>
      {contacts && row.customerId && <Contacts desk={desk} row={row} change={change} />}
    </div>
  )
}

function QueueFilter({ desk }: { desk: Desk }) {
  const { filter, customer, query, search } = desk
  return (
    <form
        className="flex max-w-full flex-wrap items-end gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          search(filter, String(new FormData(e.currentTarget).get("q") || "").trim(), customer)
        }}
      >
        <ToolbarField label="Показать" htmlFor="interactions-filter" className="w-56">
          <Select value={filter || "all"} onValueChange={(v) => search(v === "all" ? "" : v, query, customer)}>
            <SelectTrigger id="interactions-filter">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {Object.entries(filters).map(([value, text]) => (
                <SelectItem key={value} value={value}>
                  {text}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </ToolbarField>
        <Input
          key={query}
          className="w-72 max-w-full"
          name="q"
          defaultValue={query}
          aria-label="Поиск обращений"
          placeholder="Клиент, телефон, текст или сотрудник"
        />
        <Button type="submit" variant="outline">
          Найти
        </Button>
        {(customer || query) && (
          <Button type="button" variant="ghost" onClick={() => search("", "")}>
            Сбросить отбор
          </Button>
        )}
      </form>
  )
}

function Queue({ desk }: { desk: Desk }) {
  const { page, customer } = desk
  return (
    <>
      {customer && <strong>Обращения · {customer.name}</strong>}
      {page &&
        (page.items.length ? (
          <Table>
            <TableHeader>
              <TableRow>
                {["Регистрация", "Клиент", "Обращение", "Состояние", "Ответственный", "Срок"].map((h) => (
                  <TableHead key={h}>{h}</TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {page.items.map((row) => (
                <TableRow key={row.id} className="cursor-pointer" onClick={() => desk.select(row.id)}>
                  <TableCell>
                    {date(row.createdAt)}
                    <p className="text-muted-foreground">{row.organization}</p>
                  </TableCell>
                  <TableCell>
                    <Button variant="link">{title(row)}</Button>
                  </TableCell>
                  <TableCell className="max-w-72 truncate">{row.subject || row.goal || sources[row.channel]}</TableCell>
                  <TableCell>
                    <Status row={row} />
                  </TableCell>
                  <TableCell>{row.employee || "—"}</TableCell>
                  <TableCell>
                    <Deadline row={row} now={desk.now} />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : (
          <Empty>
            <EmptyHeader>
              <EmptyTitle>Обращений нет</EmptyTitle>
              <EmptyDescription>Измените отбор или зарегистрируйте обращение.</EmptyDescription>
            </EmptyHeader>
          </Empty>
        ))}
      <div className="flex gap-2">
        {desk.before && (
          <Button variant="outline" onClick={() => desk.next("")}>
            В начало
          </Button>
        )}
        {page?.next && (
          <Button variant="outline" onClick={() => desk.next(page.next ?? "")}>
            Далее
          </Button>
        )}
      </div>
    </>
  )
}

export function InteractionsForm({ meta, values, onChange }: ProcessingFormProps) {
  const can = (cmd: string) => meta.commands.some((c) => c.key === cmd)
  const desk = useInteractions(can("contacts"), typeof values.filter === "string" ? values.filter : "queue", (filter) =>
    onChange({ filter }),
  )
  return (
    <div className="flex flex-col gap-4">
      <ProcessingToolbar actions={
        <Button size="sm" variant="outline" disabled={desk.loading} onClick={desk.reload}>
          <RefreshCw data-icon="inline-start" />
          Обновить
        </Button>
      }>
        {desk.selected && (
          <Button variant="outline" onClick={() => desk.select("")}>
            <ArrowLeft data-icon="inline-start" />К списку
          </Button>
        )}
        {!desk.selected && can("register") && (
          <Button disabled={desk.loading} onClick={() => desk.dialog({ action: "register" })}>
            <Plus data-icon="inline-start" />
            Новое обращение
          </Button>
        )}
        {!desk.selected && <QueueFilter desk={desk} />}
      </ProcessingToolbar>
      {!desk.edit && desk.error && (
        <Alert variant="destructive">
          <AlertDescription>{desk.error}</AlertDescription>
        </Alert>
      )}
      {!desk.selected && <Queue desk={desk} />}
      {desk.loading ? (
        <Skeleton className="h-24 w-full" />
      ) : (
        desk.current && <Detail desk={desk} row={desk.current} change={can("change")} contacts={can("contacts")} />
      )}
      {desk.edit && <InteractionEdit desk={desk} edit={desk.edit} />}
    </div>
  )
}
