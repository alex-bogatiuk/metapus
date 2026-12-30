"use client"

import { useEffect, useRef, type RefObject } from "react"
import { createScanDetector, scannerKey } from "@/lib/barcode-scan"

/** Marks a table part that takes scans (the hook's section). */
export const SCAN_TARGET_ATTR = "data-scan-target"

/** Sets a React-controlled input's value as typing would, so its onChange runs. */
function setInputValue(input: HTMLInputElement, text: string) {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set?.call(input, text)
    input.dispatchEvent(new Event("input", { bubbles: true }))
}

/** offsetParent is no test here: it is null for a dialog, which is position: fixed. */
const isShown = (element: HTMLElement) => element.getClientRects().length > 0

/**
 * Barcode scanner input for a table part (a warehouse keeps its hands on the
 * scanner, not the mouse). A scanner types a code in a burst ended by Enter
 * (lib/barcode-scan); the hook catches it anywhere on the page, gives the
 * field the characters landed in the text it had before them (a number field
 * keeps only some of a code's digits, so they cannot be cut off), stops the
 * Enter, and hands the code over. Of several parts on a page the one holding
 * focus takes the scan, else the first visible one.
 */
export function useBarcodeScan(section: RefObject<HTMLElement | null>, enabled: boolean, onScan: (code: string) => void) {
    const handler = useRef(onScan)
    useEffect(() => { handler.current = onScan })

    useEffect(() => {
        if (!enabled) return
        const detector = createScanDetector()
        let before: { input: HTMLInputElement; text: string } | null = null
        const isTarget = () => {
            const own = section.current
            if (!own || !isShown(own)) return false
            const active = document.activeElement
            const focused = active?.closest(`[${SCAN_TARGET_ATTR}]`)
            if (focused) return focused === own
            const first = [...document.querySelectorAll<HTMLElement>(`[${SCAN_TARGET_ATTR}]`)].find(isShown)
            return first === own
        }
        const onKeyDown = (event: KeyboardEvent) => {
            const symbol = /^01\d{14}21/.test(detector.pending())
            const key = scannerKey(event, symbol)
            if (key === null) {
                detector.reset()
                return
            }
            // Never type a scan's serial or verification tail into a live lookup.
            if ((key === "\x1d" || (symbol && key.length === 1)) && isTarget()) event.preventDefault()
            const code = detector.push(key, event.timeStamp)
            const active = document.activeElement
            // The first key of a burst has not reached the field yet.
            if (detector.pending().length === 1) before = active instanceof HTMLInputElement ? { input: active, text: active.value } : null
            if (!code || !isTarget()) return
            // The scan's Enter neither submits nor opens anything.
            event.preventDefault()
            event.stopPropagation()
            if (before && before.input === active && before.input.value !== before.text) {
                setInputValue(before.input, before.text)
                // What was typed before the scan is entered now: left as a draft, it
                // would later replace the quantity the scan is about to add to.
                before.input.blur()
                before.input.focus()
            }
            handler.current(code)
        }
        document.addEventListener("keydown", onKeyDown, true)
        return () => document.removeEventListener("keydown", onKeyDown, true)
    }, [enabled, section])
}
