"use client"

import { SystemInfoSection } from "@/components/settings/system-info-section"
import { AdminPage } from "@/components/shared/admin-page"

export default function AboutPage() {
  return (
    <AdminPage title="О системе" description="Версия, сборка, состояние служб" subject="сведениям о системе">
      <SystemInfoSection />
    </AdminPage>
  )
}
