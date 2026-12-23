"use client"

import { AccessMatrix } from "@/components/settings/access-matrix"
import { AdminPage } from "@/components/shared/admin-page"

export default function AccessMatrixPage() {
  return (
    <AdminPage title="Матрица доступа" description="Сводная таблица разрешений по ролям" subject="матрице доступа" wide>
      <AccessMatrix />
    </AdminPage>
  )
}
