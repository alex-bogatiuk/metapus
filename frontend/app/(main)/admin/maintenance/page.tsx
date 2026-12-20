"use client"

import { useState } from "react"
import { Activity, Database, Gauge } from "lucide-react"

import { PermissionGate } from "@/components/auth/permission-gate"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { useRegisterMaintenance } from "@/hooks/useRegisterMaintenance"
import { SYSTEM_ADMIN } from "@/lib/system-permissions"
import { isSystemAdmin, useAuthStore } from "@/stores/useAuthStore"

import { ProcessesTab } from "./_components/processes-tab"
import { RegistersTab } from "./_components/registers-tab"

function MaintenancePageContent() {
  // The server shows what runs to the administrator's role only, not to a granted system:admin.
  const admin = useAuthStore((s) => isSystemAdmin(s.user))
  const [tab, setTab] = useState(admin ? "processes" : "registers")
  const registers = useRegisterMaintenance()

  return (
    <div className="flex h-full flex-col">
      <div className="flex items-center gap-2.5 border-b border-border px-6 py-4">
        <Gauge className="h-5 w-5 text-primary" />
        <div>
          <h1 className="text-base font-semibold tracking-tight">Диагностика и обслуживание</h1>
          <p className="text-xs text-muted-foreground">
            {admin ? "Процессы базы и блокировки, сверка остатков регистров" : "Сверка остатков регистров, статистика таблиц"}
          </p>
        </div>
      </div>
      <ScrollArea className="flex-1 [&_[data-radix-scroll-area-viewport]>div]:!block [&_[data-radix-scroll-area-viewport]>div]:!min-w-0">
        <div className="mx-auto max-w-7xl p-6">
          <Tabs value={tab} onValueChange={setTab} className="space-y-4">
            <TabsList>
              {admin && (
                <TabsTrigger value="processes" className="gap-1.5 text-xs">
                  <Activity className="h-3.5 w-3.5" />
                  Процессы и блокировки
                </TabsTrigger>
              )}
              <TabsTrigger value="registers" className="gap-1.5 text-xs">
                <Database className="h-3.5 w-3.5" />
                Остатки регистров
              </TabsTrigger>
            </TabsList>
            <TabsContent value="processes">
              <ProcessesTab />
            </TabsContent>
            <TabsContent value="registers">
              <RegistersTab {...registers} />
            </TabsContent>
          </Tabs>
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
