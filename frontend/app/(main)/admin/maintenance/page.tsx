"use client"

import { Gauge } from "lucide-react"

import { PermissionGate } from "@/components/auth/permission-gate"
import { ScrollArea } from "@/components/ui/scroll-area"
import { useRegisterMaintenance } from "@/hooks/useRegisterMaintenance"
import { SYSTEM_ADMIN } from "@/lib/system-permissions"

import { RegistersTab } from "./_components/registers-tab"

function MaintenancePageContent() {
  const registers = useRegisterMaintenance()

  return (
    <div className="flex h-full flex-col">
      <div className="flex items-center gap-2.5 border-b border-border px-6 py-4">
        <Gauge className="h-5 w-5 text-primary" />
        <div>
          <h1 className="text-base font-semibold tracking-tight">Диагностика и обслуживание</h1>
          <p className="text-xs text-muted-foreground">Сверка и пересчёт остатков регистров, статистика таблиц</p>
        </div>
      </div>
      <ScrollArea className="flex-1">
        <div className="mx-auto max-w-7xl p-6">
          <RegistersTab {...registers} />
        </div>
      </ScrollArea>
    </div>
  )
}

export default function MaintenancePage() {
  return (
    <PermissionGate permission={SYSTEM_ADMIN} subject="диагностике и обслуживанию">
      <MaintenancePageContent />
    </PermissionGate>
  )
}
