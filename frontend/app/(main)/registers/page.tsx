"use client"

/** Every register whose records the person may read. */

import Link from "next/link"
import { useMemo, useState } from "react"
import { ChevronRight } from "lucide-react"
import { useShallow } from "zustand/react/shallow"
import { MetadataLoadError } from "@/components/shared/load-error"
import { Input } from "@/components/ui/input"
import { usePermissions } from "@/hooks/use-permissions"
import { entityGroupId, groupEntities } from "@/lib/entity-groups"
import { buildRegisterUrl } from "@/lib/entity-url"
import { allowed, entityReadPermission } from "@/lib/navigation-access"
import { entityOptionState, optionAllowsEntry } from "@/lib/option-access"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useOptionAccess } from "@/stores/useOptionsStore"

export default function RegistersPage() {
    const metadata = useMetadataStore(useShallow((state) => ({
        entities: state.entities, byKey: state.byKey, byRoute: state.byRoute, loaded: state.loaded, failed: state.loadFailed,
    })))
    const permissions = usePermissions()
    const options = useOptionAccess()
    const [query, setQuery] = useState("")
    const term = query.trim().toLowerCase()
    const groups = useMemo(() => groupEntities(metadata.entities
        .filter((entity) => entity.type === "register"
            && allowed(entityReadPermission(entity), permissions.has)
            && optionAllowsEntry(entityOptionState(entity.key, metadata, options)))
        .map((entity) => ({ key: entity.key, label: entity.presentation.plural, group: entityGroupId(entity) }))
        .filter((register) => register.label.toLowerCase().includes(term))),
    [metadata, permissions, options, term])

    if (metadata.failed) return <MetadataLoadError />
    return (
        <main className="mx-auto w-full max-w-4xl space-y-6 p-6">
            <h1 className="text-xl font-semibold">Регистры</h1>
            <Input type="search" aria-label="Поиск регистров" placeholder="Название регистра"
                value={query} onChange={(event) => setQuery(event.target.value)} />
            {!metadata.loaded || permissions.loading ? <p role="status">Загрузка…</p>
                : !groups.length ? <p>{term ? "Ничего не найдено" : "Нет доступных регистров"}</p>
                : groups.map((group) => (
                    <section key={group.id} className="space-y-2">
                        <h2 className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                            <group.icon className="h-4 w-4" />{group.label}
                        </h2>
                        <div className="divide-y rounded-lg border">
                            {group.items.map((register) => (
                                <Link key={register.key} href={buildRegisterUrl(register.key)}
                                    className="flex items-center justify-between gap-4 px-4 py-3 font-medium hover:bg-muted">
                                    {register.label}
                                    <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground" />
                                </Link>
                            ))}
                        </div>
                    </section>
                ))}
        </main>
    )
}
