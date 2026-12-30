"use client"

import Link from "next/link"
import { FolderOpen } from "lucide-react"
import { Button } from "@/components/ui/button"
import { usePermissions } from "@/hooks/use-permissions"
import { CLIENT_DOSSIER_KEY } from "../lib/dossier"

/** Opens the full client dossier directly from a Counterparty card. */
export function CounterpartyDossierSection({ id }: { id: string }) {
  const { has } = usePermissions()
  if (!has(`processing:${CLIENT_DOSSIER_KEY}:run`)) return null
  return (
    <section className="flex flex-wrap items-center justify-between gap-2 rounded-lg border p-4" aria-label="Досье клиента">
      <div className="text-sm">
        <div className="font-semibold">Досье клиента</div>
        <p className="text-muted-foreground">Машины, доверенные лица, документы, работы, оборудование, следующее ТО и расчёты.</p>
      </div>
      <Button asChild size="sm" variant="outline">
        <Link href={`/processings/${CLIENT_DOSSIER_KEY}?customer=${id}`}>
          <FolderOpen data-icon="inline-start" />Открыть досье клиента
        </Link>
      </Button>
    </section>
  )
}
