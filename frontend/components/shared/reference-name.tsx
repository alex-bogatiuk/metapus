"use client"

import { useResolvedRef } from "@/lib/ref-resolver"
import type { TypedRef } from "@/types/common"

export function ReferenceName({ refType, refId }: TypedRef) {
  const { presentation, loading } = useResolvedRef({ refType, refId })
  return presentation || (loading ? "…" : refId)
}
