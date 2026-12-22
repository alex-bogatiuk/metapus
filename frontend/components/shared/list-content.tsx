"use client"

import React from "react"
import { DataTableSkeleton } from "@/components/shared/data-table-skeleton"
import { Button } from "@/components/ui/button"

interface ListContentProps {
  /** Cold-load state: no cached content exists, so skeleton is allowed. */
  initialLoading?: boolean
  /** Background reload while cached content remains visible. */
  refreshing?: boolean
  error: string | null
  isEmpty: boolean
  onRetry?: () => void
  emptyMessage?: React.ReactNode
  /** What to do about an empty list, under its message. */
  emptyAction?: React.ReactNode
  children: React.ReactNode
}

export function ListContent({
  initialLoading = false,
  refreshing = false,
  error,
  isEmpty,
  onRetry,
  emptyMessage = "Здесь пока нет записей.",
  emptyAction,
  children,
}: ListContentProps) {
  if (initialLoading) {
    return <DataTableSkeleton />
  }

  if (error && isEmpty) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 py-20 text-destructive">
        <p>{error}</p>
        {onRetry && (
          <Button variant="outline" size="sm" onClick={onRetry}>
            Повторить
          </Button>
        )}
      </div>
    )
  }

  if (isEmpty) {
    return (
      <div className="flex flex-col items-center justify-center gap-3 px-4 py-20 text-center text-muted-foreground">
        <p>{emptyMessage}</p>
        {emptyAction}
      </div>
    )
  }

  return (
    <div aria-busy={refreshing || undefined}>
      {children}
    </div>
  )
}
