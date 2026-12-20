"use client"

import { ScrollArea } from "@/components/ui/scroll-area"
import { MerchantAccessList } from "@/configuration/crypto/components/settings/merchants-section"

export default function AdminMerchantsPage() {
  return (
    <div className="flex h-full flex-col">
      <div className="border-b px-6 py-4">
        <h2 className="text-base font-semibold">Мерчанты</h2>
        <p className="mt-0.5 text-sm text-muted-foreground">Управление пользователями и доступом</p>
      </div>
      <ScrollArea className="flex-1">
        <div className="p-4">
          <MerchantAccessList />
        </div>
      </ScrollArea>
    </div>
  )
}
