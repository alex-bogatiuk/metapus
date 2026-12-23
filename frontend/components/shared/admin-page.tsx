"use client"

import { createElement, type ReactNode } from "react"
import { usePathname } from "next/navigation"
import { PermissionGate } from "@/components/auth/permission-gate"
import { ScrollArea } from "@/components/ui/scroll-area"
import { getRouteIcon } from "@/lib/entity-icon"
import { SYSTEM_ADMIN } from "@/lib/system-permissions"
import { cn } from "@/lib/utils"

interface AdminPageProps {
  title: string
  description: string
  /** What the user cannot open, in the dative: "журналу событий" */
  subject: string
  /** Permission that opens the page; the system administration one by default */
  permission?: string
  /** For wide tables */
  wide?: boolean
  children: ReactNode
}

/** A page of the «Администрирование» section: its access check, heading and scrolling content. */
export function AdminPage({ title, description, subject, permission = SYSTEM_ADMIN, wide = false, children }: AdminPageProps) {
  const pathname = usePathname()
  return (
    <PermissionGate permission={permission} subject={subject}>
      <div className="flex h-full min-h-0 flex-col">
        <div className="flex shrink-0 items-center gap-2.5 border-b border-border px-6 py-4">
          {createElement(getRouteIcon(pathname), { className: "h-5 w-5 shrink-0 text-primary" })}
          <div className="min-w-0">
            <h1 className="text-base font-semibold tracking-tight">{title}</h1>
            <p className="text-xs text-muted-foreground">{description}</p>
          </div>
        </div>
        <ScrollArea fitWidth className="min-h-0 flex-1">
          <div className={cn("mx-auto p-6", wide ? "max-w-6xl" : "max-w-4xl")}>{children}</div>
        </ScrollArea>
      </div>
    </PermissionGate>
  )
}
