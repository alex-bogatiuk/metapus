"use client"

import type { CSSProperties } from "react"
import { Toaster } from "sonner"
import "@/lib/error-toast"

/** The close button stands on the right corner, as in dialogs and tabs; sonner puts it on the left one. */
const CLOSE_ON_THE_RIGHT = {
    "--toast-close-button-start": "unset",
    "--toast-close-button-end": "0",
    "--toast-close-button-transform": "translate(35%, -35%)",
} as CSSProperties

/** The notifications of the application; errors stay longer than the rest and can be closed. */
export function AppToaster() {
    return (
        <Toaster
            richColors
            position="top-right"
            duration={1500}
            style={CLOSE_ON_THE_RIGHT}
            toastOptions={{ closeButtonAriaLabel: "Закрыть уведомление" }}
        />
    )
}
