"use client"

import { AdminPage } from "@/components/shared/admin-page"
import { MerchantAccessList } from "@/configuration/crypto/components/settings/merchants-section"

export default function AdminMerchantsPage() {
  return (
    <AdminPage title="Доступ к мерчантам" description="Кто работает с мерчантом: владельцы, менеджеры, наблюдатели" subject="доступу к мерчантам" permission="merchant_users:read">
      <MerchantAccessList />
    </AdminPage>
  )
}
