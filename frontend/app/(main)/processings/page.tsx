"use client"

import Link from "next/link"
import { useState } from "react"
import { Input } from "@/components/ui/input"
import { ScrollArea } from "@/components/ui/scroll-area"
import { INDEX_GRID } from "@/lib/index-grid"
import { useProcessings } from "@/hooks/useProcessings"
import { groupProcessings } from "@/lib/navigation-areas"

export default function ProcessingsPage() {
    const { data, error, isLoading } = useProcessings()
    const [query, setQuery] = useState("")
    const term = query.trim().toLowerCase()
    const groups = groupProcessings((data ?? []).filter(item =>
        [item.label, item.subsystem, item.description].some(text => text.toLowerCase().includes(term))))
    return (
        <ScrollArea fitWidth className="flex-1">
            <main className="flex w-full flex-col gap-6 p-4">
                <h1 className="text-sm font-semibold md:sr-only">Обработки</h1>
                <Input type="search" aria-label="Поиск обработок" placeholder="Название или подсистема" className="max-w-md"
                    value={query} onChange={event => setQuery(event.target.value)} />
                {error ? <p role="alert">Не удалось загрузить список обработок.</p>
                    : isLoading ? <p role="status">Загрузка…</p>
                    : !groups.length ? <p>{term ? "Ничего не найдено" : "Нет доступных обработок"}</p>
                    : groups.map(([title, items]) => (
                        <section key={title} className="space-y-2">
                            <h2 className="text-sm font-medium text-muted-foreground">{title}</h2>
                            <div className={INDEX_GRID}>
                                {items.map(item => (
                                    <Link key={item.key} href={item.url} className="block rounded-md px-3 py-2 hover:bg-muted">
                                        <div className="text-sm font-medium">{item.label}</div>
                                        {item.description && <p className="text-xs text-muted-foreground">{item.description}</p>}
                                    </Link>
                                ))}
                            </div>
                        </section>
                    ))}
            </main>
        </ScrollArea>
    )
}
