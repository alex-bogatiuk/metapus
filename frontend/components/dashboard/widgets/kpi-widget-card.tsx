"use client"

import Link from "next/link"
import type { ReactNode } from "react"
import { ChevronRight, type LucideIcon } from "lucide-react"
import { cn } from "@/lib/utils"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { StatusBadge } from "@/components/dashboard/widgets/widget-state"

export type KpiTone = "default" | "calm" | "busy" | "problem"

export interface KpiWidgetCardProps {
  title: string
  icon: LucideIcon
  value: string | number | null
  subtitle?: string
  badge?: {
    text: string
    tone?: "neutral" | "success" | "warning" | "destructive" | "info"
  }
  tone?: KpiTone
  href?: string
  interactive?: boolean
  loading?: boolean
  error?: Error | null
  onRetry?: () => void
}

function CardSurface({
  href,
  label,
  interactive,
  children,
}: {
  href?: string
  label: string
  interactive: boolean
  children: ReactNode
}) {
  const className = "group flex h-full min-w-0 flex-1 flex-col justify-between gap-3 px-4 py-3.5"
  if (interactive && href) {
    return (
      <Link
        href={href}
        aria-label={`Открыть: ${label}`}
        className={cn(
          className,
          "outline-none transition-colors duration-150 hover:bg-muted/50 focus-visible:bg-muted/50 focus-visible:ring-[3px] focus-visible:ring-inset focus-visible:ring-ring/25 motion-reduce:transition-none",
        )}
      >
        {children}
      </Link>
    )
  }
  return <div className={className}>{children}</div>
}

/**
 * KpiWidgetCard — reusable platform presenter for single-metric KPI dashboard widgets.
 *
 * Uses Tailwind design tokens only and disables link navigation while in edit mode
 * so drag-and-drop never triggers accidental route transitions.
 */
export function KpiWidgetCard({
  title,
  icon: Icon,
  value,
  subtitle,
  badge,
  tone = "default",
  href,
  interactive = true,
  loading = false,
  error = null,
  onRetry,
}: KpiWidgetCardProps) {
  return (
    <CardSurface href={href} label={title} interactive={interactive && !error}>
      <div className="flex items-center justify-between gap-2">
        <span className="line-clamp-2 text-[13px] font-medium leading-snug text-foreground/80">
          {title}
        </span>
        <span
          aria-hidden
          className={cn(
            "flex size-7 shrink-0 items-center justify-center rounded-md [&_svg]:size-4",
            tone === "calm" && "bg-success/10 text-success",
            tone === "busy" && "bg-warning/10 text-warning",
            tone === "problem" && "bg-destructive/10 text-destructive",
            tone === "default" && "bg-primary/10 text-primary",
          )}
        >
          <Icon />
        </span>
      </div>

      {loading ? (
        <div className="space-y-2">
          <Skeleton className="h-7 w-24" />
          <Skeleton className="h-3.5 w-32" />
        </div>
      ) : error ? (
        <div className="flex items-center justify-between gap-2">
          <span className="truncate text-xs text-destructive" title={error.message}>
            Ошибка загрузки
          </span>
          {onRetry && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-7 shrink-0 text-xs"
              onClick={onRetry}
            >
              Повторить
            </Button>
          )}
        </div>
      ) : (
        <div className="flex items-end justify-between gap-2">
          <div className="min-w-0">
            <div
              className={cn(
                "truncate text-[24px] font-semibold leading-none tracking-tight tabular-nums",
                tone === "calm" && "text-muted-foreground",
              )}
              title={value != null ? String(value) : undefined}
            >
              {value ?? "—"}
            </div>
            {subtitle && (
              <p className="mt-1.5 truncate text-xs text-muted-foreground" title={subtitle}>
                {subtitle}
              </p>
            )}
          </div>
          <span className="flex shrink-0 items-center gap-1">
            {badge && <StatusBadge tone={badge.tone ?? "neutral"}>{badge.text}</StatusBadge>}
            {interactive && href && (
              <ChevronRight
                aria-hidden
                className="size-3.5 shrink-0 text-muted-foreground opacity-0 transition-[opacity,transform] duration-150 group-hover:translate-x-0.5 group-hover:opacity-100 group-focus-visible:opacity-100 motion-reduce:transition-none"
              />
            )}
          </span>
        </div>
      )}
    </CardSurface>
  )
}
