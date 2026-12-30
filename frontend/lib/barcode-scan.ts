/**
 * Telling a barcode scanner from a person: a scanner types a whole code in a
 * burst (a few milliseconds per key) and ends it with Enter; people type
 * slower and unevenly. A burst of at least MIN_LENGTH printable keys, each
 * within MAX_GAP of the one before, ended by Enter, is a scan. The Shift a
 * scanner presses for a capital letter is part of the burst.
 */
export const SCAN_MAX_GAP_MS = 40
export const SCAN_MIN_LENGTH = 4

export interface ScanDetector {
    /**
     * Feeds a key with its time. Returns the scanned code when Enter ends a
     * burst, else null. A slow key starts a new burst.
     */
    push: (key: string, time: number) => string | null
    /** The keys of the current burst (what a scan typed so far). */
    pending: () => string
    reset: () => void
}

export function createScanDetector(maxGap = SCAN_MAX_GAP_MS, minLength = SCAN_MIN_LENGTH): ScanDetector {
    let buffer = ""
    let last = -Infinity
    return {
        push(key, time) {
            const quick = time - last <= maxGap
            if (key === "Shift") {
                // After a pause it is a person's: the key it shifts starts anew.
                if (quick) last = time
                return null
            }
            last = time
            if (key === "Enter") {
                const code = quick && buffer.length >= minLength ? buffer : null
                buffer = ""
                return code
            }
            if (key.length !== 1) {
                buffer = ""
                return null
            }
            buffer = quick ? buffer + key : key
            return null
        },
        pending: () => buffer,
        reset() {
            buffer = ""
            last = -Infinity
        },
    }
}

// A keyboard wedge sends US physical keys even when the workstation uses
// the Russian layout. Use this translation only inside a symbol scan.
type ScanKey = Pick<KeyboardEvent, "key" | "code" | "ctrlKey" | "shiftKey" | "altKey" | "metaKey">

export function scannerKey(event: ScanKey, symbol: boolean): string | null {
    if (event.altKey || event.metaKey) return null
    if (event.key === "Control") return "Shift"
    if (event.ctrlKey) return event.code === "BracketRight" || event.key === "]" ? "\x1d" : null
    if (!symbol || event.key.length !== 1) return event.key
    if (/^Key[A-Z]$/.test(event.code)) {
        const letter = event.code.slice(3)
        return event.shiftKey ? letter : letter.toLowerCase()
    }
    if (/^Digit[0-9]$/.test(event.code)) return event.shiftKey ? ")!@#$%^&*("[Number(event.code[5])] : event.code[5]
    const punctuation: Record<string, string> = {
        BracketLeft: "[{", BracketRight: "]}", Backslash: "\\|", Minus: "-_", Equal: "=+",
        Quote: "'\"", Semicolon: ";:", Slash: "/?", Comma: ",<", Period: ".>", Backquote: "\x60~",
    }
    return punctuation[event.code]?.[event.shiftKey ? 1 : 0] ?? event.key
}

type ScanColumn = { field: string; identity: (value: string) => string; valid: (value: string) => boolean }
let symbolColumn: ((code: string) => ScanColumn | null) | undefined
let symbolField: string | undefined
export function isSymbolField(name: string) { return name === symbolField }
export function registerSymbolColumn(field: string, resolve: (code: string) => ScanColumn | null) {
    symbolField = field
    symbolColumn = resolve
}
export function scannedColumn(code: string) {
    return symbolColumn?.(code)
}
