"use client"

import { PermissionGate } from "@/components/auth/permission-gate"
import { SYSTEM_ADMIN } from "@/lib/system-permissions"
/**
 * Find References — admin tool page.
 *
 * Analogous to 1C's "Найти ссылки на объект" or "Search for object references".
 * Allows selecting any entity via CompoundReferenceField and displays
 * all objects that reference it across all registered tables.
 */

import { useState, useCallback, useEffect } from "react"
import { useRouter, useSearchParams } from "next/navigation"
import { Search, Loader2, ArrowLeft, ExternalLink } from "lucide-react"
import { Button } from "@/components/ui/button"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table"
import { Badge } from "@/components/ui/badge"
import { CompoundReferenceField } from "@/components/shared/compound-reference-field"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useTabsStore } from "@/stores/useTabsStore"
import { resolveTitleFromUrl } from "@/lib/tab-utils"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { api } from "@/lib/api"
import type { TypedRef, FoundReference, RegisterReference } from "@/types/common"

function FindReferencesPageContent() {
    const router = useRouter()
    const searchParams = useSearchParams()
    const openTab = useTabsStore((s) => s.openTab)
    const entities = useMetadataStore(s => s.entities)
    const getEntityByName = useMetadataStore((s) => s.getEntityByName)
    const getLabel = useMetadataStore((s) => s.getLabel)

    // ── State ────────────────────────────────────────────────────────────
    // "Удаление помеченных объектов" opens the page with the object in the URL.
    const [targetRef, setTargetRef] = useState<TypedRef>(() => ({
        refType: searchParams.get("entityName") ?? "",
        refId: searchParams.get("entityId") ?? "",
    }))
    const [targetPresentation, setTargetPresentation] = useState("")
    const [results, setResults] = useState<FoundReference[]>([])
    const [registers, setRegisters] = useState<RegisterReference[]>([])
    const [loading, setLoading] = useState(false)
    const [searched, setSearched] = useState(false)

    // ── Handlers ─────────────────────────────────────────────────────────
    const handleRefChange = useCallback((ref: TypedRef | null, presentation: string) => {
        setTargetRef(ref ?? { refType: "", refId: "" })
        setTargetPresentation(presentation)
        setResults([])
        setRegisters([])
        setSearched(false)
    }, [])

    const search = useCallback(async (target: TypedRef) => {
        if (!target.refType || !target.refId) return

        setLoading(true)
        try {
            const data = await api.system.findReferences({
                entityName: target.refType,
                entityId: target.refId,
            })
            setResults(data.items)
            setRegisters(data.registers ?? [])
            setSearched(true)
        } catch {
            setResults([])
            setRegisters([])
            setSearched(true)
        } finally {
            setLoading(false)
        }
    }, [])

    const handleSearch = useCallback(() => search(targetRef), [search, targetRef])

    const initialEntityName = searchParams.get("entityName")
    const initialEntityId = searchParams.get("entityId")
    useEffect(() => {
        if (!initialEntityName || !initialEntityId) return
        const target = { refType: initialEntityName, refId: initialEntityId }
        setTargetRef(target)
        void search(target)
    }, [initialEntityName, initialEntityId, search])

    const navigateToEntity = useCallback(
        (entityName: string, entityId: string) => {
            const meta = getEntityByName(entityName)
            if (!meta?.routePrefix || (meta.type !== "catalog" && meta.type !== "document")) return
            const url = buildEntityUrlByRoute(meta.routePrefix, meta.type, entityId)

            openTab({ id: url, title: resolveTitleFromUrl(url), url })
            router.push(url)
        },
        [getEntityByName, openTab, router],
    )

    // ── Render ────────────────────────────────────────────────────────────
    return (
        <ScrollArea fitWidth className="flex-1">
        <div className="space-y-6 p-6">
            {/* Header */}
            <div className="flex items-center gap-3">
                <Button variant="ghost" size="icon" onClick={() => router.back()}>
                    <ArrowLeft className="h-4 w-4" />
                </Button>
                <div>
                    <h1 className="text-2xl font-semibold tracking-tight">
                        Поиск ссылок на объект
                    </h1>
                    <p className="text-sm text-muted-foreground mt-1">
                        Поиск всех документов, справочников и записей регистров сведений, ссылающихся на выбранный объект
                    </p>
                </div>
            </div>

            {/* Search form */}
            <Card>
                <CardHeader className="pb-4">
                    <CardTitle className="text-base">Объект для поиска</CardTitle>
                    <CardDescription>
                        Выберите тип и объект, ссылки на который нужно найти
                    </CardDescription>
                </CardHeader>
                <CardContent>
                    <div className="flex items-end gap-3 max-sm:flex-col">
                        <div className="min-w-0 flex-1 max-sm:w-full">
                            <CompoundReferenceField
                                value={targetRef.refId ? targetRef : null}
                                allowedRefTypes={entities.filter(e => e.type === "catalog" || e.type === "document").map(e => e.name)}
                                onChange={handleRefChange}
                                placeholder="Тип объекта…"
                            />
                        </div>
                        <Button
                            onClick={handleSearch}
                            disabled={!targetRef.refType || !targetRef.refId || loading}
                        >
                            {loading ? (
                                <Loader2 className="h-4 w-4 animate-spin mr-2" />
                            ) : (
                                <Search className="h-4 w-4 mr-2" />
                            )}
                            Найти
                        </Button>
                    </div>
                </CardContent>
            </Card>

            {/* Results */}
            {searched && (
                <Card>
                    <CardHeader className="pb-3">
                        <CardTitle className="text-base flex items-center gap-2">
                            Результаты
                            <Badge variant="secondary" className="font-mono">
                                {results.length + registers.length}
                            </Badge>
                        </CardTitle>
                        {targetPresentation && (
                            <CardDescription>
                                Ссылки на: {targetPresentation}
                            </CardDescription>
                        )}
                    </CardHeader>
                    <CardContent>
                        {results.length === 0 && registers.length === 0 ? (
                            <div className="text-center py-8 text-muted-foreground">
                                <p className="text-sm">
                                    Ссылки на данный объект не найдены.
                                </p>
                                <p className="text-xs mt-1">
                                    Объект можно безопасно удалить.
                                </p>
                            </div>
                        ) : results.length > 0 && (
                            <Table>
                                <TableHeader>
                                    <TableRow>
                                        <TableHead className="w-[50px]">№</TableHead>
                                        <TableHead>Объект</TableHead>
                                        <TableHead>Тип</TableHead>
                                        <TableHead>Поле</TableHead>
                                        <TableHead className="w-[50px]" />
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {results.map((ref, idx) => {
                                        const entityLabel = getLabel(
                                            getEntityByName(ref.sourceEntityName)?.key ?? ref.sourceEntityName,
                                            "singular",
                                        )
                                        return (
                                            <TableRow
                                                key={`${ref.sourceEntityName}-${ref.sourceId}-${idx}`}
                                                className="cursor-pointer hover:bg-primary/5"
                                                onClick={() => navigateToEntity(ref.sourceEntityName, ref.sourceId)}
                                            >
                                                <TableCell className="text-muted-foreground text-xs">
                                                    {idx + 1}
                                                </TableCell>
                                                <TableCell className="font-medium text-sm">
                                                    {ref.presentation || ref.sourceId.slice(0, 8) + "…"}
                                                    {ref.deletionMark && (
                                                        <Badge variant="secondary" className="ml-2 text-xs font-normal">Помечен на удаление</Badge>
                                                    )}
                                                    {ref.posted && (
                                                        <Badge variant="outline" className="ml-2 text-xs font-normal">Проведён</Badge>
                                                    )}
                                                </TableCell>
                                                <TableCell>
                                                    <Badge
                                                        variant={ref.sourceEntityType === "document" ? "default" : "outline"}
                                                        className="text-xs"
                                                    >
                                                        {entityLabel}
                                                    </Badge>
                                                </TableCell>
                                                <TableCell className="text-xs text-muted-foreground font-mono">
                                                    {ref.sourceField}
                                                </TableCell>
                                                <TableCell>
                                                    <ExternalLink className="h-3.5 w-3.5 text-muted-foreground/60" />
                                                </TableCell>
                                            </TableRow>
                                        )
                                    })}
                                </TableBody>
                            </Table>
                        )}
                        {registers.length > 0 && (
                            <div className={results.length > 0 ? "mt-6 space-y-2" : "space-y-2"}>
                                <h3 className="text-sm font-medium">Записи регистров сведений и настройки</h3>
                                <p className="text-xs text-muted-foreground">
                                    У них нет карточки: показано, сколько записей ссылаются на объект в каждом поле.
                                </p>
                                <Table aria-label="Записи регистров сведений и настройки">
                                    <TableHeader>
                                        <TableRow>
                                            <TableHead>Регистр или настройки</TableHead>
                                            <TableHead>Поле</TableHead>
                                            <TableHead className="text-right">Записей</TableHead>
                                        </TableRow>
                                    </TableHeader>
                                    <TableBody>
                                        {registers.map((ref) => (
                                            <TableRow key={`${ref.registerKey}-${ref.field}`}>
                                                <TableCell className="text-sm font-medium">{ref.registerLabel}</TableCell>
                                                <TableCell className="text-sm text-muted-foreground">{ref.fieldLabel}</TableCell>
                                                <TableCell className="text-right text-sm tabular-nums">{ref.count}</TableCell>
                                            </TableRow>
                                        ))}
                                    </TableBody>
                                </Table>
                            </div>
                        )}
                    </CardContent>
                </Card>
            )}
        </div>
        </ScrollArea>
    )
}

export default function FindReferencesPage() {
  return (
    <PermissionGate permission={SYSTEM_ADMIN} subject="поиску ссылок">
      <FindReferencesPageContent />
    </PermissionGate>
  )
}
