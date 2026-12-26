"use client"

/**
 * ObjectHistoryPage is the history of a catalog item or a document: the writes
 * on the left, each with what it did in words, and on the right the object as
 * the chosen write left it, with the changes marked where they are. A document
 * with statuses has a second tab with the time in each.
 */

import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from "react"
import Link from "next/link"
import useSWR from "swr"
import { ArrowLeft } from "lucide-react"
import { DocumentStatusHistory } from "@/components/shared/document-status-history"
import { LoadError, MetadataLoadError } from "@/components/shared/load-error"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { useTabTitle } from "@/hooks/useTabTitle"
import { api, apiFetch } from "@/lib/api"
import { getSessionGeneration } from "@/lib/auth-scope"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { plural } from "@/lib/marked-objects"
import { historyDay, historyPhrases, historyTime, historyValueText } from "@/lib/object-history"
import { cn } from "@/lib/utils"
import { useMetadataStore } from "@/stores/useMetadataStore"
import type * as Contract from "@/types/generated/http-contracts"

type HistoryRecord = Contract.ObjectHistoryRecord
type Change = Contract.ObjectHistoryChange
type Value = Contract.ObjectHistoryValue
type Part = Contract.ObjectVersionPart
type Line = Contract.ObjectVersionLine
type Cell = Contract.ObjectVersionCell

/** Phrases of a write shown in the list; the table has them all. */
const FIRST_PHRASES = 2
/** A longer table opens with its changed lines alone. */
const LONG_TABLE = 100

/** What was read stays as it was: a record is never rewritten. */
const readOnce = { revalidateOnFocus: false, revalidateOnReconnect: false, shouldRetryOnError: false }

interface ObjectHistoryPageProps {
    type: "catalog" | "document"
    routePrefix: string
    id: string
}

export function ObjectHistoryPage({ type, routePrefix, id }: ObjectHistoryPageProps) {
    const entity = useMetadataStore((s) => s.byRoute[routePrefix])
    const loaded = useMetadataStore((s) => s.loaded)
    const failed = useMetadataStore((s) => s.loadFailed)
    const known = entity?.type === type ? entity : undefined
    const objectPath = `/${type}/${known?.routePrefix ?? routePrefix}/${id}`
    const generation = getSessionGeneration()
    const meta = useSWR(known ? [generation, "history-meta", known.name] : null, () => api.meta.getEntity(known!.name), readOnce)
    const object = useSWR(known ? [generation, "history-object", objectPath] : null,
        () => apiFetch<{ number?: string; name?: string }>(objectPath), { ...readOnce, revalidateOnMount: true })

    const label = known?.presentation.singular ?? ""
    const name = object.data?.number || object.data?.name
    useTabTitle(name ? `История: ${name}` : undefined, label)

    if (!known) {
        if (failed) return <MetadataLoadError />
        return <p role="status" className="p-6 text-sm text-muted-foreground">{loaded ? "История недоступна." : "Загрузка…"}</p>
    }
    const error = meta.error ?? object.error
    const changes = !!meta.data?.history
    const statuses = !!meta.data?.statuses
    const derivedStatus = !!meta.data?.fields.some((field) => field.name === meta.data?.statuses?.field && field.readOnly)
    return (
        <div className="flex h-full flex-col bg-workspace-surface">
            <div className="flex flex-wrap items-center gap-2 border-b bg-card px-4 py-2">
                <Button variant="ghost" size="icon" className="h-7 w-7" asChild>
                    <Link href={buildEntityUrlByRoute(known.routePrefix ?? routePrefix, type, id)} aria-label={`Назад: ${label}`}>
                        <ArrowLeft className="h-3.5 w-3.5" />
                    </Link>
                </Button>
                <h1 className="text-sm font-semibold">История изменений</h1>
                <Badge variant="secondary" className="h-6 min-w-0 rounded-full px-2.5 text-[11px] font-medium">
                    <span className="truncate">{name ? `${label} ${name}` : label}</span>
                </Badge>
            </div>
            {error ? (
                <div className="p-4">
                    <LoadError message={error instanceof Error ? error.message : "Не удалось загрузить историю"}
                        retry={async () => { await Promise.all([meta.mutate(), object.mutate()]) }} />
                </div>
            ) : !meta.data || !object.data ? (
                <p role="status" className="p-4 text-sm text-muted-foreground">Загрузка…</p>
            ) : !statuses ? (changes ? <Changes objectPath={objectPath} /> : <p className="p-4 text-sm text-muted-foreground">История недоступна.</p>)
                : !changes ? <div className="min-h-0 flex-1 overflow-y-auto p-4"><Statuses objectPath={objectPath} derived={derivedStatus} /></div> : (
                    <Tabs defaultValue="changes" className="flex min-h-0 flex-1 flex-col">
                        <div className="border-b bg-card px-4">
                            <TabsList variant="line" className="border-b-0">
                                <TabsTrigger variant="line" value="changes" className="text-[13px]">Изменения</TabsTrigger>
                                <TabsTrigger variant="line" value="statuses" className="text-[13px]">Статусы</TabsTrigger>
                            </TabsList>
                        </div>
                        <TabsContent value="changes" className="mt-0 flex min-h-0 flex-1 flex-col"><Changes objectPath={objectPath} /></TabsContent>
                        <TabsContent value="statuses" className="mt-0 min-h-0 flex-1 overflow-y-auto p-4"><Statuses objectPath={objectPath} derived={derivedStatus} /></TabsContent>
                    </Tabs>
                )}
        </div>
    )
}

function Statuses({ objectPath, derived }: { objectPath: string; derived: boolean }) {
    return (
        <div className="max-w-xl space-y-3">
            {derived && (
                <p className="text-sm text-muted-foreground">Статус ставит система по полям документа. Изменения этих полей — на вкладке «Изменения».</p>
            )}
            <DocumentStatusHistory documentPath={objectPath} />
        </div>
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

function useObjectHistory(objectPath: string): ObjectHistory {
    const [records, setRecords] = useState<HistoryRecord[]>([])
    const [cursor, setCursor] = useState<string | undefined>()
    const [loading, setLoading] = useState(true)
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
        read(undefined)
        return () => request.current?.abort()
    }, [read])

    return {
        records, loading, failed, hasMore: cursor !== undefined,
        more: () => {
            setLoading(true)
            setFailed(false)
            read(cursor)
        },
    }
}

function Changes({ objectPath }: { objectPath: string }) {
    const history = useObjectHistory(objectPath)
    const { records, hasMore, loading, failed, more } = history
    const [chosen, setChosen] = useState<string | null>(null)
    const [onlyChanged, setOnlyChanged] = useState<boolean | null>(null)
    const at = Math.max(0, records.findIndex((record) => record.id === chosen))
    const selected = records[at]
    const status = (
        <>
            {failed && (
                <div role="alert" className="flex flex-wrap items-center gap-3 p-3">
                    <span className="text-destructive">Не удалось загрузить историю</span>
                    <Button variant="outline" size="sm" onClick={more}>Повторить</Button>
                </div>
            )}
            {loading && <p role="status" className="p-3 text-muted-foreground">Загрузка…</p>}
        </>
    )
    if (!selected) {
        return (
            <div className="p-1 text-sm">
                {status}
                {!loading && !failed && <p className="p-3 text-muted-foreground">Изменений пока нет. История ведётся с момента включения.</p>}
            </div>
        )
    }
    return (
        <div className="flex min-h-0 flex-1 flex-col text-sm md:flex-row">
            <nav aria-label="Версии" className="max-h-[38%] shrink-0 overflow-y-auto border-b md:max-h-none md:w-72 md:border-b-0 md:border-r">
                <RecordList records={records} selected={at} onSelect={setChosen} />
                {status}
                {!loading && !failed && hasMore && <div className="p-3"><Button variant="outline" size="sm" onClick={more}>Показать ещё</Button></div>}
            </nav>
            <VersionView key={selected.id} objectPath={objectPath} record={selected} previous={records[at + 1]} first={!hasMore && at === records.length - 1}
                onlyChanged={onlyChanged} onOnlyChanged={setOnlyChanged} />
        </div>
    )
}

/** The arrows go through the versions, so the list is one stop of the Tab key. */
function RecordList({ records, selected, onSelect }: { records: HistoryRecord[]; selected: number; onSelect: (id: string) => void }) {
    const list = useRef<HTMLDivElement>(null)
    const days: { day: string; records: { record: HistoryRecord; at: number }[] }[] = []
    records.forEach((record, at) => {
        const day = historyDay(record.at)
        const last = days.at(-1)
        if (last?.day === day) last.records.push({ record, at })
        else days.push({ day, records: [{ record, at }] })
    })
    const onKeyDown = (event: KeyboardEvent) => {
        const target = { ArrowDown: selected + 1, ArrowUp: selected - 1, Home: 0, End: records.length - 1 }[event.key]
        if (target === undefined) return
        event.preventDefault()
        const next = Math.min(Math.max(target, 0), records.length - 1)
        onSelect(records[next].id)
        list.current?.querySelectorAll<HTMLButtonElement>("button")[next]?.focus()
    }
    return (
        <div ref={list} onKeyDown={onKeyDown}>
            {days.map(({ day, records }) => (
                <section key={day} aria-label={day}>
                    <h2 className="sticky top-0 border-b bg-muted px-3 py-1 text-xs font-medium text-muted-foreground">{day}</h2>
                    <ol>
                        {records.map(({ record, at }) => (
                            <li key={record.id} className="border-b">
                                <RecordButton record={record} selected={at === selected} onSelect={() => onSelect(record.id)} />
                            </li>
                        ))}
                    </ol>
                </section>
            ))}
        </div>
    )
}

function RecordButton({ record, selected, onSelect }: { record: HistoryRecord; selected: boolean; onSelect: () => void }) {
    const phrases = historyPhrases(record)
    return (
        <button type="button" tabIndex={selected ? 0 : -1} aria-current={selected || undefined} onClick={onSelect}
            className={cn("block w-full px-3 py-2 text-left outline-none focus-visible:ring-[3px] focus-visible:ring-inset focus-visible:ring-ring/50",
                selected ? "bg-info/10" : "hover:bg-muted/60")}>
            <span className="flex items-baseline gap-2">
                <time dateTime={record.at} className="font-medium tabular-nums">{historyTime(record.at)}</time>
                <span className="min-w-0 truncate text-xs text-muted-foreground">{record.author || "Система"}</span>
            </span>
            {phrases.length === 0 && <span className="block text-[13px]">{record.title}</span>}
            {phrases.slice(0, FIRST_PHRASES).map((phrase, index) => <span key={index} className="line-clamp-2 break-words text-[13px]">{phrase}</span>)}
            {phrases.length > FIRST_PHRASES && <span className="block text-xs text-muted-foreground">и ещё {phrases.length - FIRST_PHRASES}</span>}
        </button>
    )
}

interface VersionViewProps {
    objectPath: string
    record: HistoryRecord
    /** The record before this one, when it is loaded. */
    previous: HistoryRecord | undefined
    /** Nothing is recorded before this one. */
    first: boolean
    /** null until the person chooses. */
    onlyChanged: boolean | null
    onOnlyChanged: (only: boolean) => void
}

function VersionView({ objectPath, record, previous, first, onlyChanged, onOnlyChanged }: VersionViewProps) {
    const { data, error, mutate } = useSWR([getSessionGeneration(), "object-version", objectPath, record.id],
        () => apiFetch<Contract.ObjectVersionResponse>(`${objectPath}/history/${record.id}`), readOnce)
    const lines = data?.parts.flatMap((part) => part.lines) ?? []
    const only = onlyChanged ?? lines.length > LONG_TABLE
    const changed = historyPhrases(record).length > 0
    return (
        <section aria-label="Версия" className="min-h-0 min-w-0 flex-1 space-y-4 overflow-auto p-4">
            <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-2">
                <div>
                    <h2 className="font-medium">{historyDay(record.at)}, {historyTime(record.at)} · {record.title}</h2>
                    <p className="text-xs text-muted-foreground">
                        {record.author || "Система"}. {changed
                            ? `Сравнение с предыдущей версией${previous ? ` (${historyDay(previous.at)}, ${historyTime(previous.at)})` : ""}`
                            : first ? "Первая запись в истории" : "Данные не изменились"}
                    </p>
                </div>
                {lines.length > 0 && (
                    <label className="flex items-center gap-2 text-[13px]">
                        <Checkbox checked={only} onCheckedChange={(checked) => onOnlyChanged(checked === true)} />
                        Только изменённые строки
                    </label>
                )}
            </div>
            {record.fields.length > 0 && <Fields changes={record.fields} />}
            {error ? (
                <div role="alert" className="flex flex-wrap items-center gap-3">
                    <span className="text-destructive">Не удалось загрузить эту версию</span>
                    <Button variant="outline" size="sm" onClick={() => void mutate()}>Повторить</Button>
                </div>
            ) : !data ? <p role="status" className="text-muted-foreground">Загрузка…</p> : (
                <>
                    {data.parts.map((part, index) => <PartTable key={index} part={part} onlyChanged={only} />)}
                    {data.totals.length > 0 && (
                        <dl className="space-y-1 text-right tabular-nums">
                            {data.totals.map((change, index) => (
                                <div key={index}>
                                    <dt className="inline text-muted-foreground">{change.label}: </dt>
                                    <dd className="inline font-medium"><Changed was={change.old} now={change.new} inline /></dd>
                                </div>
                            ))}
                        </dl>
                    )}
                    {!changed && first && (
                        <p className="text-xs text-muted-foreground">
                            При создании значения полей не записываются. Исходное значение поля видно в его первом изменении.
                        </p>
                    )}
                </>
            )}
        </section>
    )
}

function Fields({ changes }: { changes: Change[] }) {
    return (
        <dl className="grid max-w-3xl gap-x-4 gap-y-1 sm:grid-cols-[minmax(8rem,max-content)_minmax(0,1fr)]">
            {changes.map((change, index) => (
                <div key={index} className="contents">
                    <dt className="break-words py-0.5 text-muted-foreground">{change.label}</dt>
                    <dd className="min-w-0 break-words">
                        <span className="inline-block max-w-full rounded-sm bg-warning/10 px-1.5 py-0.5">
                            {change.hidden ? "Значение изменено" : <Changed was={change.old} now={change.new} inline />}
                        </span>
                    </dd>
                </div>
            ))}
        </dl>
    )
}

/** The value before a change is struck out over the new one, or before it in a row. */
function Changed({ was, now, inline = false }: { was?: Value; now?: Value; inline?: boolean }) {
    if (!was) return now ? <>{historyValueText(now)}</> : null
    return (
        <>
            <span className="sr-only">было </span>
            <del className={cn("font-normal text-muted-foreground", !inline && "block")}>{historyValueText(was)}</del>
            <span className="sr-only"> стало </span>
            {inline && " "}
            {now && historyValueText(now)}
        </>
    )
}

const LINE_VIEW: Record<string, { words: string; row: string; tag: string }> = {
    added: { words: "Строка добавлена", row: "bg-success/10", tag: "text-success" },
    removed: { words: "Строка удалена", row: "bg-destructive/10", tag: "text-destructive" },
}

function PartTable({ part, onlyChanged }: { part: Part; onlyChanged: boolean }) {
    const same = part.lines.filter((line) => line.kind === "same").length
    const lines = onlyChanged ? part.lines.filter((line) => line.kind !== "same") : part.lines
    const names = Math.max(0, part.columns.findIndex((column) => column.names))
    return (
        <div className="space-y-2">
            <h3 className="text-xs font-medium text-muted-foreground">{part.label}</h3>
            {lines.length > 0 && (
                <div className="overflow-x-auto rounded-md border">
                    <table className="w-full border-collapse text-[13px]">
                        <thead>
                            <tr className="border-b bg-muted/60 text-xs text-muted-foreground">
                                <th scope="col" className="w-10 px-2 py-1.5 text-right font-medium">№</th>
                                {part.columns.map((column, index) => (
                                    <th key={index} scope="col" className={cn("px-2 py-1.5 font-medium", column.numeric ? "text-right" : "text-left")}>{column.label}</th>
                                ))}
                            </tr>
                        </thead>
                        <tbody>
                            {lines.map((line, index) => <LineRow key={index} line={line} part={part} names={names} />)}
                        </tbody>
                    </table>
                </div>
            )}
            {onlyChanged && same > 0 && (
                <p className="text-xs text-muted-foreground">Без изменений: {same} {plural(same, "строка", "строки", "строк")}</p>
            )}
            {part.omitted > 0 && (
                <p className="text-xs text-muted-foreground">
                    Ещё {part.omitted} {plural(part.omitted, "строка изменена", "строки изменены", "строк изменено")}, но что именно — не записано
                </p>
            )}
            {!part.complete && (
                <p className="text-xs text-muted-foreground">
                    {part.lines.length > 0
                        ? "Показаны только записанные изменения: остальные строки на этот момент восстановить нельзя"
                        : "Строки на этот момент восстановить нельзя"}
                </p>
            )}
        </div>
    )
}

function LineRow({ line, part, names }: { line: Line; part: Part; names: number }) {
    const view = LINE_VIEW[line.kind]
    return (
        <tr className={cn("border-b align-top last:border-b-0", view?.row)}>
            <td className="px-2 py-1.5 text-right tabular-nums text-muted-foreground">{line.no}</td>
            {part.columns.map((column, index) => {
                const cell = line.cells[index]
                const words = index !== names ? undefined : view?.words ?? (column.names && cell.was ? "Заменено" : undefined)
                return (
                    <td key={index} className={cn("px-2 py-1.5", column.numeric ? "whitespace-nowrap text-right tabular-nums" : "break-words",
                        // An amount that follows from the others is not what the person changed.
                        (cell.was || cell.hidden) && !cell.derived && "bg-warning/10")}>
                        {words && <span className={cn("block text-xs font-medium", view?.tag ?? "text-warning")}>{words}</span>}
                        <CellValue cell={cell} removed={line.kind === "removed"} />
                    </td>
                )
            })}
        </tr>
    )
}

function CellValue({ cell, removed }: { cell: Cell; removed: boolean }) {
    if (cell.hidden) return <>Значение изменено</>
    if (cell.was) return <Changed was={cell.was} now={cell.value} />
    if (!cell.value) return null
    if (cell.value.kind === "empty") return <span className="text-muted-foreground">—</span>
    return removed ? <del>{historyValueText(cell.value)}</del> : <>{historyValueText(cell.value)}</>
}
