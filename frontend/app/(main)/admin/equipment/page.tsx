"use client"

import { PermissionGate } from "@/components/auth/permission-gate"
import { EquipmentPageContent } from "@/components/equipment/equipment-page-content"
import { EQUIPMENT_READ } from "@/lib/system-permissions"

export default function EquipmentPage() {
  return (
    <PermissionGate permission={EQUIPMENT_READ} subject="подключаемому оборудованию">
      <EquipmentPageContent />
    </PermissionGate>
  )
}
