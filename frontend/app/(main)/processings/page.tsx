"use client"

import Link from "next/link"
import { useState } from "react"
import { ChevronRight } from "lucide-react"
import { Input } from "@/components/ui/input"
import { useProcessings } from "@/hooks/useProcessings"
import { groupProcessings } from "@/lib/navigation-areas"

export default function ProcessingsPage() {
    const { data, error, isLoading } = useProcessings()
    const [query, setQuery] = useState("")
    const term = query.trim().toLowerCase()
    const groups = groupProcessings((data ?? []).filter(item =>
        [item.label, item.subsystem, item.description].some(text => text.toLowerCase().includes(term))))
    return (
        <main className="mx-auto w-full max-w-4xl space-y-6 p-6">
            <h1 className="text-xl font-semibold">Обработки</h1>
            <Input type="search" aria-label="Поиск обработок" placeholder="Название или подсистема"
                value={query} onChange={event => setQuery(event.target.value)} />
            {error ? <p role="alert">Не удалось загрузить список обработок.</p>
                : isLoading ? <p role="status">Загрузка…</p>
                : !groups.length ? <p>{term ? "Ничего не найдено" : "Нет доступных обработок"}</p>
                : groups.map(([title, items]) => (
                    <section key={title} className="space-y-2">
                        <h2 className="text-sm font-medium text-muted-foreground">{title}</h2>
                        <div className="divide-y rounded-lg border">
                            {items.map(item => (
                                <Link key={item.key} href={item.url} className="flex items-center justify-between gap-4 p-4 hover:bg-muted">
                                    <div>
                                        <div className="font-medium">{item.label}</div>
                                        {item.description && <p className="text-sm text-muted-foreground">{item.description}</p>}
                                    </div>
                                    <ChevronRight className="size-4 shrink-0" />
                                </Link>
                            ))}
                        </div>
                    </section>
                ))}
        </main>
    )
}
