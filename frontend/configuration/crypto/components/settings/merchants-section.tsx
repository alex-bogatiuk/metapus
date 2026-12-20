"use client"

import { useState } from "react"
import useSWR from "swr"
import { useDebouncedValue } from "@/hooks/useDebouncedValue"
import { cryptoApi } from "@/configuration/crypto/lib/api"
import type { CursorListParams } from "@/types/common"
import { useRouter } from "next/navigation"
import { Input } from "@/components/ui/input"
import { Badge } from "@/components/ui/badge"
import { Skeleton } from "@/components/ui/skeleton"
import { Button } from "@/components/ui/button"
import { Store, Search, ChevronRight, Users, ExternalLink } from "lucide-react"

export function MerchantsSection() {
  const router = useRouter()
  return (
    <div className="space-y-4">
      <div className="rounded-lg border bg-muted/30 px-4 py-3 text-sm text-muted-foreground">
        Здесь вы можете управлять пользователями мерчантов — назначать доступ к платформе
        и устанавливать роли (Владелец, Менеджер, Наблюдатель). Пользователи не имеют
        доступа к данным других клиентов.
      </div>
      <MerchantAccessList action={
        <Button variant="outline" size="sm" onClick={() => router.push("/admin/merchants")}>
          <ExternalLink className="mr-1.5 h-3.5 w-3.5" />
          Открыть
        </Button>
      } />
    </div>
  )
}

export function MerchantAccessList({ action }: { action?: React.ReactNode }) {
  const [search, setSearch] = useState("")
  const query = useDebouncedValue(search.trim(), 250)
  return (
    <div className="space-y-4">
      <div className="flex items-center gap-3">
        <div className="relative flex-1">
          <Search className="absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            className="pl-9 h-8 text-sm"
            placeholder="Поиск по названию или коду…"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>
        {action}
      </div>
      <MerchantPage key={query} search={query} />
    </div>
  )
}

function MerchantPage({ search }: { search: string }) {
  const router = useRouter()
  const [cursor, setCursor] = useState<Pick<CursorListParams, "before" | "after">>({})
  const { data, error, mutate } = useSWR(
    ["merchant-access", search, cursor],
    () => cryptoApi.merchants.list({ limit: 50, search, ...cursor }),
  )

  if (error) return (
    <div role="alert" className="flex items-center justify-between text-sm">
      Не удалось загрузить список мерчантов
      <Button variant="outline" size="sm" onClick={() => void mutate()}>Повторить</Button>
    </div>
  )

  return (
    <div className="space-y-1">
      {!data ? (
        Array.from({ length: 4 }).map((_, i) => (
          <Skeleton key={i} className="h-14 w-full rounded-lg" />
        ))
      ) : data.items.length === 0 ? (
        <div className="flex flex-col items-center justify-center py-12 text-muted-foreground gap-2">
          <Store className="h-7 w-7 opacity-40" />
          <p className="text-sm">
            {search ? "Ничего не найдено" : "Мерчанты не созданы"}
          </p>
        </div>
      ) : (
        data.items.map((merchant) => (
          <button
            key={merchant.id}
            onClick={() => router.push(`/admin/merchants/${merchant.id}/users`)}
            className="flex w-full items-center justify-between rounded-lg border bg-card px-4 py-3 text-left transition-colors hover:bg-accent hover:text-accent-foreground"
          >
            <div className="flex items-center gap-3 min-w-0">
              <Store className="h-4 w-4 shrink-0 text-muted-foreground" />
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <span className="text-sm font-medium truncate">{merchant.name}</span>
                  {!merchant.isActive && (
                    <Badge variant="secondary" className="text-[10px] shrink-0">
                      Неактивен
                    </Badge>
                  )}
                </div>
                <div className="text-xs text-muted-foreground font-mono mt-0.5">
                  {merchant.code}
                </div>
              </div>
            </div>
            <div className="flex items-center gap-2 text-muted-foreground shrink-0 ml-4">
              <Users className="h-3.5 w-3.5" />
              <ChevronRight className="h-4 w-4" />
            </div>
          </button>
        ))
      )}
      {data && (data.hasPrev || data.hasMore) && (
        <div className="flex justify-end gap-2 pt-2">
          <Button variant="outline" size="sm" disabled={!data.hasPrev || !data.prevCursor}
            onClick={() => setCursor({ before: data.prevCursor })}>Назад</Button>
          <Button variant="outline" size="sm" disabled={!data.hasMore || !data.nextCursor}
            onClick={() => setCursor({ after: data.nextCursor })}>Далее</Button>
        </div>
      )}
    </div>
  )
}
