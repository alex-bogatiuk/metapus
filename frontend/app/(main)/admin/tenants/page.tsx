"use client"

import { TenantOverviewSection } from "@/components/settings/tenant-overview-section"
import { AdminPage } from "@/components/shared/admin-page"

export default function TenantsPage() {
  return (
    <AdminPage title="Тенанты" description="Мониторинг тенантов и версий схем" subject="тенантам">
      <TenantOverviewSection />
    </AdminPage>
  )
}
