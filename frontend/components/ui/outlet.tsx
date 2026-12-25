"use client"

import type { ReactNode } from "react"
import { createPortal } from "react-dom"

/** Draws its children in another place of the page, which gives its element; nothing while there is none. */
export function Outlet({ to, children }: { to: HTMLElement | null | undefined; children: ReactNode }) {
    return to ? createPortal(children, to) : null
}
