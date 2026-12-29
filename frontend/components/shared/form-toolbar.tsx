"use client"

import { useCompactMode } from "@/hooks/useCompactMode"
import { useCloseTab } from "@/hooks/useCloseTab"
import Link from "next/link"
import { ArrowLeft, MoreHorizontal, HelpCircle, type LucideIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import { NamedDocumentStateIcon, type DocumentState } from "@/components/shared/document-state-icon"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"

/** A badge beside the title. */
const TITLE_BADGE = "rounded-full px-2.5 text-xs font-medium"

export interface FormToolbarMenuItem {
  label: string
  icon?: LucideIcon
  onClick?: () => void
  destructive?: boolean
  disabled?: boolean
}

interface FormToolbarProps {
  title: string
  onHelp?: () => void
  status?: {
    label: string
    variant?: "default" | "secondary" | "outline" | "destructive" | "success"
  }
  /** Whether the document is posted: the icon it has in the lists. */
  documentState?: DocumentState
  /** The stage of work the document is at, beside whether it is posted: in the colour of the lists. */
  stage?: string
  primaryAction?: {
    label: string
    variant?: "default" | "success"
    onClick?: () => void
    disabled?: boolean
  }
  secondaryActions?: {
    label: string
    onClick?: () => void
    hideOnDesktop?: boolean
    disabled?: boolean
  }[]
  extraMenuItems?: FormToolbarMenuItem[]
  /** Buttons that open a menu of their own (create from this document, print), before the icons and «Ещё». */
  menuButtons?: React.ReactNode
  /** Optional icon-only buttons rendered after menuButtons (for movements, related docs, etc.) */
  toolbarIcons?: {
    icon: React.ReactNode
    title: string
    onClick?: () => void
  }[]
  /** List of this form's entity type; «К списку» goes there. */
  backHref?: string
  /** Saved record id; the list selects it when it passes the list's filters. */
  backTargetId?: string
  /** Replaces the default back navigation, e.g. to confirm unsaved changes first. */
  onClose?: () => void
  sticky?: boolean
  children?: React.ReactNode
}

import { getStatusColorClass } from "@/lib/status-colors"
import { cn } from "@/lib/utils"

export function FormToolbar({
  title,
  onHelp,
  status,
  documentState,
  stage,
  primaryAction,
  secondaryActions = [],
  extraMenuItems,
  menuButtons,
  toolbarIcons,
  backHref,
  backTargetId,
  onClose,
  sticky = true,
  children,
}: FormToolbarProps) {
  const { showInList } = useCloseTab()
  const backToRecord = !onClose && backHref && backTargetId
    ? () => showInList(backHref, backTargetId)
    : undefined
  const handleBack = onClose ?? backToRecord
  const backLink = handleBack ? undefined : backHref

  const compact = useCompactMode()

  return (
    <div data-material="workspace" className={cn("border-b", sticky && "sticky top-0 z-20")}>
      <div className={cn("flex flex-wrap items-center gap-2 px-4", compact ? "py-1" : "py-2")}>
        {/* The way back stays beside the title, and a long title wraps within its own row. */}
        <div className="flex min-w-0 max-w-full items-center gap-2 max-md:flex-1">
          <div className="flex shrink-0 items-center gap-1">
            <Button type="button" variant="ghost" size="icon" className="h-7 w-7" aria-label="К списку" onClick={handleBack} asChild={!!backLink}>
              {backLink ? (
                <Link href={backLink} aria-label="К списку">
                  <ArrowLeft className="h-3.5 w-3.5" />
                </Link>
              ) : (
                <ArrowLeft className="h-3.5 w-3.5" />
              )}
            </Button>
          </div>

          <div className="flex min-w-0 md:mr-4 flex-wrap items-center gap-2">
            <div className="min-w-0">
              <h1 className={cn("break-words font-semibold text-foreground", compact ? "text-xs" : "text-sm")}>{title}</h1>
            </div>
            {status && (
              <Badge
                variant="secondary"
                className={cn(
                  TITLE_BADGE, "animate-badge-in",
                  compact ? "h-5" : "h-6",
                  status.variant === "success" && "bg-success/10 text-success",
                  status.variant === "destructive" && "bg-destructive/10 text-destructive",
                  (status.variant === "outline" || !status.variant) && "bg-muted text-muted-foreground",
                  status.variant === "default" && "bg-primary/10 text-primary-foreground",
                  status.variant === "secondary" && "bg-secondary text-secondary-foreground"
                )}
              >
                {status.label}
              </Badge>
            )}
            {documentState && <NamedDocumentStateIcon state={documentState} />}
            {stage && (
              <Badge
                variant="secondary"
                data-stage
                className={cn(TITLE_BADGE, compact ? "h-5" : "h-6", getStatusColorClass(stage))}
              >
                {stage}
              </Badge>
            )}
          </div>
        </div>

        {/* Commands that do not fit beside the title take the next row whole; on a phone they always do.
            Below lg the help button goes before them and stays in the title's row. */}
        <div className="flex min-w-0 grow basis-auto flex-wrap items-center gap-2 empty:hidden max-lg:order-last max-md:basis-full">
          {primaryAction && (
            <Button
              type="button"
              size="sm"
              variant={primaryAction.variant === "success" ? "success" : "default"}
              onClick={primaryAction.onClick}
              disabled={primaryAction.disabled}
            >
              {primaryAction.label}
            </Button>
          )}

          {children}

          {secondaryActions
            .filter((a) => !a.hideOnDesktop)
            .map((action, i) => (
              <Button
                type="button"
                key={i}
                variant="outline"
                size="sm"
                onClick={action.onClick}
                disabled={action.disabled}
                className="hidden md:flex"
              >
                {action.label}
              </Button>
            ))}

          {menuButtons}

          {(toolbarIcons ?? []).map((ti, i) => (
            <Button
              key={i}
              variant="ghost"
              size="icon"
              className="h-7 w-7"
              onClick={ti.onClick}
              title={ti.title}
            >
              {ti.icon}
            </Button>
          ))}

          {(secondaryActions.length > 0 || !!extraMenuItems?.length) && <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button type="button" variant="outline" size="sm" className={cn("ml-auto", !extraMenuItems?.length && "md:hidden")}>
                Ещё
                <MoreHorizontal className="ml-1.5 h-3.5 w-3.5" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="min-w-48 max-w-80">
              <DropdownMenuGroup>
              {secondaryActions
                .map((action, i) => (
                  <DropdownMenuItem
                    key={`hidden-${i}`}
                    onClick={action.onClick}
                    disabled={action.disabled}
                    // Its text stands under that of the items with icons.
                    className={cn("md:hidden", extraMenuItems?.some((item) => item.icon) && "pl-[1.875rem]")}
                  >
                    {action.label}
                  </DropdownMenuItem>
                ))}
              {(extraMenuItems ?? []).map((item, i) => (
                <DropdownMenuItem
                  key={`extra-${i}`}
                  onClick={item.onClick}
                  disabled={item.disabled}
                  className={item.destructive ? "text-destructive focus:text-destructive" : undefined}
                >
                  {item.icon && <item.icon className="mr-2 h-3.5 w-3.5 shrink-0" />}
                  {item.label}
                </DropdownMenuItem>
              ))}
              </DropdownMenuGroup>
            </DropdownMenuContent>
          </DropdownMenu>}

        </div>

        {onHelp && <div className="ml-auto flex shrink-0 items-center gap-1">
          <Button type="button" variant="ghost" size="icon" className="h-7 w-7" aria-label="Справка по настройке аккаунта" onClick={onHelp}>
            <HelpCircle className="h-3.5 w-3.5" />
          </Button>
        </div>}
      </div>
    </div>
  )
}
