"use client"

import { useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react"
import { toast } from "sonner"
import { ScanChoiceDialog } from "@/components/shared/scan-choice-dialog"
import { useBarcodeScan } from "@/hooks/useBarcodeScan"
import { findScanned, type ScannedItem } from "@/lib/item-scan"

interface ItemScanOptions {
    section: RefObject<HTMLElement | null>
    enabled: boolean
    endpoint: string | null
    /** Scans still being looked up are dropped when it changes. */
    scope: string
    /** Runs as a scan comes, before its lookup. */
    onStart?: () => void
    onItem: (item: ScannedItem) => void
}

/**
 * Scans that find items of a catalog. They are looked up at once and applied
 * in the order they came, so a code read twice counts twice. A code of several
 * items waits for the user's choice; render the returned element.
 */
export function useItemScan({ section, enabled, endpoint, scope, onStart, onItem }: ItemScanOptions): ReactNode {
    const [choice, setChoice] = useState<{ code: string; items: ScannedItem[]; choose: (item: ScannedItem | null) => void } | null>(null)
    const revision = useRef(0)
    const queue = useRef<Promise<void>>(Promise.resolve())
    const apply = useRef(onItem)
    useLayoutEffect(() => { apply.current = onItem })
    useLayoutEffect(() => {
        const own = revision.current
        return () => {
            revision.current = own + 1
            setChoice((open) => { open?.choose(null); return null })
        }
    }, [scope, endpoint])

    useBarcodeScan(section, enabled, (code) => {
        if (choice) {
            toast.warning("Сначала выберите товар по прошлому коду")
            return
        }
        onStart?.()
        if (!endpoint) return
        const own = revision.current
        const lookup = findScanned(endpoint, code).catch(() => null)
        queue.current = queue.current.then(async () => {
            const items = await lookup
            if (own !== revision.current) return
            if (!items) {
                toast.error(`Не удалось найти «${code}»`)
                return
            }
            if (!items.length) {
                toast.error(`Штрихкод «${code}» не найден`)
                return
            }
            const item = items.length === 1 ? items[0] : await new Promise<ScannedItem | null>((choose) => setChoice({ code, items, choose }))
            setChoice(null)
            if (item && own === revision.current) apply.current(item)
        })
    })

    return choice && <ScanChoiceDialog code={choice.code} items={choice.items} onChoose={choice.choose} />
}
