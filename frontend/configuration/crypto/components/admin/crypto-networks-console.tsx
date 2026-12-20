"use client"

import { useCallback, useRef } from "react"
import useSWR from "swr"
import { AlertTriangle, Network, RefreshCw } from "lucide-react"

import { useTabDirty } from "@/hooks/useTabDirty"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"

import { useExpandedCards } from "@/hooks/useExpandedCards"
import { CryptoNetworkCard } from "./crypto-networks/crypto-network-card"

import { cryptoApi } from "@/configuration/crypto/lib/api"
export function CryptoNetworksConsole() {
  const dirtyNetworks = useRef(new Set<string>())
  const { markDirty, markClean } = useTabDirty()
  const { data, error, isLoading, isValidating, mutate } = useSWR(
    "admin-crypto-networks",
    cryptoApi.cryptoNetworks.list,
    { refreshInterval: 15_000, revalidateOnFocus: true }
  )
  const items = data?.items ?? []
  const expansion = useExpandedCards("metapus-admin-crypto-networks-expanded", items.map(({ network }) => network.id))

  const handleDirtyChange = useCallback(
    (networkId: string, dirty: boolean) => {
      if (dirty) dirtyNetworks.current.add(networkId)
      else dirtyNetworks.current.delete(networkId)
      if (dirtyNetworks.current.size > 0) markDirty()
      else markClean()
    },
    [markClean, markDirty]
  )

  if (isLoading) {
    return (
      <div className="flex flex-col gap-4">
        <Skeleton className="h-12 w-full" />
        <Skeleton className="h-24 w-full" />
        <Skeleton className="h-24 w-full" />
      </div>
    )
  }
  if (error) {
    return (
      <Alert variant="destructive">
        <AlertTriangle />
        <AlertTitle>Не удалось загрузить сети</AlertTitle>
        <AlertDescription>Обновите страницу или проверьте соединение с сервером.</AlertDescription>
      </Alert>
    )
  }

  if (items.length === 0) {
    return (
      <Alert>
        <Network />
        <AlertTitle>Сети не настроены</AlertTitle>
        <AlertDescription>Добавьте блокчейн-сеть в каталог и примените миграцию тенанта.</AlertDescription>
      </Alert>
    )
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-muted-foreground">
          Страница обновляет данные каждые 15 секунд. Воркер публикует состояние каждые 30 секунд. URL и секреты RPC не возвращаются API.
        </p>
        <div className="flex flex-wrap items-center gap-2">
          {items.length > 1 ? (
            <>
              <Button
                variant="outline"
                size="sm"
                onClick={() => expansion.setAll(true)}
                disabled={expansion.allExpanded}
              >
                Развернуть все
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => expansion.setAll(false)}
                disabled={expansion.allCollapsed}
              >
                Свернуть все
              </Button>
            </>
          ) : null}
          <Button variant="outline" size="sm" onClick={() => void mutate()} disabled={isValidating}>
            <RefreshCw data-icon="inline-start" className={isValidating ? "animate-spin" : undefined} />
            Обновить
          </Button>
        </div>
      </div>
      {items.map((state) => (
        <CryptoNetworkCard
          key={state.network.id}
          incoming={state}
          expanded={expansion.isExpanded(state.network.id)}
          onExpandedChange={(expanded) => expansion.setExpanded(state.network.id, expanded)}
          onUpdated={mutate}
          onDirtyChange={handleDirtyChange}
        />
      ))}
    </div>
  )
}
