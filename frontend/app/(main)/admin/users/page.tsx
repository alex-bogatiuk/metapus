"use client"

import { UsersRolesSection } from "@/components/settings/users-roles-section"
import { AdminPage } from "@/components/shared/admin-page"

export default function UsersPage() {
  return (
    <AdminPage title="Пользователи и роли" description="Кто работает в системе и что ему разрешено" subject="пользователям и ролям">
      <UsersRolesSection />
    </AdminPage>
  )
}
