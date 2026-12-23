"use client"

import { IntegrationsSection } from "@/components/settings/integrations-section"
import { AdminPage } from "@/components/shared/admin-page"

export default function IntegrationsPage() {
  return (
    <AdminPage title="Интеграции и автоматизации" description="Каналы доставки, правила автоматизации" subject="интеграциям и автоматизациям">
      <IntegrationsSection />
    </AdminPage>
  )
}
