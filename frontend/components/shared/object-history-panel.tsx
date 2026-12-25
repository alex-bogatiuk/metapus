"use client"

/**
 * ObjectHistoryPanel is the history of a catalog item or a document beside its
 * form: what each write changed and, for a document with statuses, how long it
 * stayed in each. The server gives ready labels and names; only amounts, dates
 * and numbers are written here, by the person's settings.
 */

import { useCallback, useEffect, useRef, useState } from "react"
import { format, isSameYear, parseISO } from "date-fns"
import { ru } from "date-fns/locale"
import { DocumentStatusHistory } from "@/components/shared/document-status-history"
import { Button } from "@/components/ui/button"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { apiFetch } from "@/lib/api"
import { fmtDate, fmtRawAmount } from "@/lib/format"
import { plural } from "@/lib/marked-objects"
import { cn } from "@/lib/utils"
import type * as Contract from "@/types/generated/http-contracts"

type HistoryRecord = Contract.ObjectHistoryRecord
type Change = Contract.ObjectHistoryChange
type Value = Contract.ObjectHistoryValue

/** Lines of a table part shown before «Показать все строки». */
const FIRST_LINES = 5

interface ObjectHistoryPanelProps {
    open: boolean
    onOpenChange: (open: boolean) => void
    /** The object's API path, e.g. "/document/customer-order/<id>". */
    objectPath: string
    /** What the form calls the object. */
    title: string
    changes: boolean
    statuses: boolean
}

export function ObjectHistoryPanel({ open, onOpenChange, objectPath, title, changes, statuses }: ObjectHistoryPanelProps) {
    // The panel has no trigger of its own to give the focus back to.
    const opener = useRef<Element | null>(null)
    return (
        <Sheet open={open} onOpenChange={onOpenChange}>
            <SheetContent
                className="flex w-full flex-col gap-4 sm:max-w-xl"
                onOpenAutoFocus={() => { opener.current = document.activeElement }}
                onCloseAutoFocus={(event) => {
                    event.preventDefault()
                    if (opener.current instanceof HTMLElement) opener.current.focus()
                }}
            >
                <SheetHeader className="pr-8 text-left">
                    <SheetTitle>История</SheetTitle>
                    <SheetDescription>{title}</SheetDescription>
                </SheetHeader>
                <HistoryBody objectPath={objectPath} changes={changes} statuses={statuses} />
            </SheetContent>
        </Sheet>
    )
}

/** Its state lives while the panel is open, so each opening reads anew. */
function HistoryBody({ objectPath, changes, statuses }: Pick<ObjectHistoryPanelProps, "objectPath" | "changes" | "statuses">) {
    const history = useObjectHistory(objectPath, changes)
    const scroll = "-mx-6 min-h-0 flex-1 overflow-y-auto px-6"
    if (!statuses) return <div className={scroll}><ChangeList history={history} /></div>
    if (!changes) return <div className={scroll}><DocumentStatusHistory documentPath={objectPath} /></div>
    return (
        <Tabs defaultValue="changes" className="flex min-h-0 flex-1 flex-col">
            <TabsList className="self-start">
                <TabsTrigger value="changes">Изменения</TabsTrigger>
                <TabsTrigger value="statuses">Статусы</TabsTrigger>
            </TabsList>
            <TabsContent value="changes" className={cn(scroll, "mt-4")}><ChangeList history={history} /></TabsContent>
            <TabsContent value="statuses" className={cn(scroll, "mt-4")}><DocumentStatusHistory documentPath={objectPath} /></TabsContent>
        </Tabs>
    )
}

interface ObjectHistory {
    records: HistoryRecord[]
    hasMore: boolean
    loading: boolean
    failed: boolean
    more: () => void
}

/** The next page with something in it: a page is empty when all its records are closed to the person. */
async function readPage(objectPath: string, cursor: string | undefined, signal: AbortSignal): Promise<Contract.ObjectHistoryResponse> {
    let next = cursor
    for (;;) {
        const query: string = next ? `?cursor=${encodeURIComponent(next)}` : ""
        const page = await apiFetch<Contract.ObjectHistoryResponse>(`${objectPath}/history${query}`, { signal })
        if (page.items.length > 0 || !page.nextCursor) return page
        next = page.nextCursor
    }
}

function useObjectHistory(objectPath: string, enabled: boolean): ObjectHistory {
    const [records, setRecords] = useState<HistoryRecord[]>([])
    const [cursor, setCursor] = useState<string | undefined>()
    const [loading, setLoading] = useState(enabled)
    const [failed, setFailed] = useState(false)
    const request = useRef<AbortController | null>(null)

    const read = useCallback((from: string | undefined) => {
        const controller = new AbortController()
        request.current = controller
        readPage(objectPath, from, controller.signal).then(
            (page) => {
                if (controller.signal.aborted) return
                setRecords((shown) => [...shown, ...page.items])
                setCursor(page.nextCursor)
                setLoading(false)
            },
            () => {
                if (controller.signal.aborted) return
                setFailed(true)
                setLoading(false)
            },
        )
    }, [objectPath])

    useEffect(() => {
        if (enabled) read(undefined)
        return () => request.current?.abort()
    }, [enabled, read])

    return {
        records, loading, failed, hasMore: cursor !== undefined,
        more: () => {
            setLoading(true)
            setFailed(false)
            read(cursor)
        },
    }
}

function ChangeList({ history }: { history: ObjectHistory }) {
    const { records, hasMore, loading, failed, more } = history
    const days: { day: string; records: HistoryRecord[] }[] = []
    for (const record of records) {
        const day = dayTitle(record.at)
        const last = days.at(-1)
        if (last?.day === day) last.records.push(record)
        else days.push({ day, records: [record] })
    }
    return (
        <div className="space-y-5 pb-2 text-sm">
            {days.map(({ day, records }) => (
                <section key={day} aria-label={day} className="space-y-3">
                    <h3 className="text-xs font-medium text-muted-foreground">{day}</h3>
                    <ol className="space-y-4">
                        {records.map((record) => <RecordView key={record.id} record={record} />)}
                    </ol>
                </section>
            ))}
            {failed && (
                <div role="alert" className="flex flex-wrap items-center gap-3">
                    <span className="text-destructive">Не удалось загрузить историю</span>
                    <Button variant="outline" size="sm" onClick={more}>Повторить</Button>
                </div>
            )}
            {loading && <p role="status" className="text-muted-foreground">Загрузка…</p>}
            {!loading && !failed && hasMore && <Button variant="outline" size="sm" onClick={more}>Показать ещё</Button>}
            {!loading && !failed && records.length === 0 && (
                <p className="text-muted-foreground">Изменений пока нет. История ведётся с момента включения.</p>
            )}
        </div>
    )
}

function dayTitle(at: string): string {
    const date = parseISO(at)
    return format(date, isSameYear(date, new Date()) ? "d MMMM" : "d MMMM yyyy", { locale: ru })
}

function RecordView({ record }: { record: HistoryRecord }) {
    return (
        <li className="space-y-1.5">
            <div className="flex flex-wrap items-baseline gap-x-2">
                <time dateTime={record.at} className="tabular-nums text-muted-foreground">{format(parseISO(record.at), "HH:mm")}</time>
                <span className="font-medium">{record.title}</span>
                <span className="ml-auto break-words text-muted-foreground">{record.author || "Система"}</span>
            </div>
            <ChangeRows changes={record.fields} />
            {record.parts.map((part, index) => <PartView key={index} part={part} />)}
            <ChangeRows changes={record.totals} />
        </li>
    )
}

function ChangeRows({ changes }: { changes: Change[] }) {
    if (changes.length === 0) return null
    return (
        <dl className="space-y-1">
            {changes.map((change, index) => (
                <div key={index} className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-x-3">
                    <dt className="break-words text-muted-foreground">{change.label}</dt>
                    <dd className="break-words"><ChangeValue change={change} /></dd>
                </div>
            ))}
        </dl>
    )
}

function ChangeValue({ change }: { change: Change }) {
    if (change.hidden) return <>Значение изменено</>
    if (!change.old || !change.new) return <ValueText value={change.new ?? change.old} />
    return (
        <>
            <span className="sr-only">было </span>
            <span className={cn("text-muted-foreground", change.old.kind !== "empty" && "line-through")}><ValueText value={change.old} /></span>
            <span aria-hidden="true"> → </span>
            <span className="sr-only"> стало </span>
            <ValueText value={change.new} />
        </>
    )
}

const numbers = new Intl.NumberFormat("ru-RU", { maximumFractionDigits: 20 })

function ValueText({ value }: { value: Value | undefined }) {
    if (!value) return null
    switch (value.kind) {
        case "empty":
        case "unavailable":
            return <span className="italic text-muted-foreground">{value.text}</span>
        case "money":
            return <span className="tabular-nums">{fmtRawAmount(value.text, value.decimalPlaces)}</span>
        case "number":
            return <span className="tabular-nums">{numbers.format(value.text as Intl.StringNumericLiteral)}</span>
        case "date":
            return <span className="tabular-nums">{fmtDate(value.text)}</span>
        case "datetime":
            return <span className="tabular-nums">{fmtDate(value.text)} {format(parseISO(value.text), "HH:mm")}</span>
        default:
            return <>{value.text}</>
    }
}

const LINE_SIGNS: Record<string, { sign: string; words: string; color: string }> = {
    added: { sign: "+", words: "добавлена строка", color: "text-success" },
    removed: { sign: "−", words: "удалена строка", color: "text-destructive" },
    changed: { sign: "~", words: "изменена строка", color: "text-muted-foreground" },
}

function PartView({ part }: { part: Contract.ObjectHistoryPart }) {
    const [all, setAll] = useState(false)
    const lines = all ? part.lines : part.lines.slice(0, FIRST_LINES)
    return (
        <div className="space-y-1.5">
            <p className="text-muted-foreground">{part.label}</p>
            <ul className="space-y-1.5">
                {lines.map((line, index) => <LineView key={index} line={line} />)}
            </ul>
            {lines.length < part.lines.length && (
                <Button variant="link" size="sm" className="h-auto p-0" onClick={() => setAll(true)}>Показать все строки: {part.lines.length}</Button>
            )}
            {part.omitted > 0 && (
                <p className="text-muted-foreground">
                    Ещё {part.omitted} {plural(part.omitted, "строка изменена", "строки изменены", "строк изменено")}, значения не сохранены
                </p>
            )}
        </div>
    )
}

function LineView({ line }: { line: Contract.ObjectHistoryLine }) {
    const { sign, words, color } = LINE_SIGNS[line.kind] ?? LINE_SIGNS.changed
    return (
        <li className="grid grid-cols-[1rem_minmax(0,1fr)]">
            <span aria-hidden="true" className={cn("font-medium", color)}>{sign}</span>
            <div className="space-y-0.5">
                <p className="break-words"><span className="sr-only">{words} </span>{line.title}</p>
                {line.kind === "changed" ? <ChangeRows changes={line.changes} /> : (
                    <p className="break-words text-muted-foreground">
                        {line.changes.map((change, index) => (
                            <span key={index}>{index > 0 && " · "}{change.label} <ChangeValue change={change} /></span>
                        ))}
                    </p>
                )}
            </div>
        </li>
    )
}
