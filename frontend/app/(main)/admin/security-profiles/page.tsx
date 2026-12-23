"use client"

import { SecurityProfilesSection } from "@/components/settings/security-profiles-section"
import { AdminPage } from "@/components/shared/admin-page"

export default function SecurityProfilesPage() {
  return (
    <AdminPage title="Профили безопасности" description="Доступ к данным, скрытие полей, условия" subject="профилям безопасности">
      <SecurityProfilesSection />
    </AdminPage>
  )
}
