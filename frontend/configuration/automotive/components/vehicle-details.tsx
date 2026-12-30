"use client"

import Link from "next/link"
import { FolderOpen } from "lucide-react"
import { Button } from "@/components/ui/button"
import { usePermissions } from "@/hooks/use-permissions"
import { CLIENT_DOSSIER_KEY } from "../lib/dossier"
import { VehicleRecommendations } from "./recommendations"
import { VehicleOrders } from "./vehicle-orders"

/** What the card of a car shows under its fields. */
export function VehicleDetails({ id }: { id: string }) {
  const { has } = usePermissions()
  return (
    <div className="flex flex-col gap-6">
      {has(`processing:${CLIENT_DOSSIER_KEY}:run`) && (
        <section className="flex flex-wrap items-center justify-between gap-2 rounded-lg border p-4" aria-label="Досье автомобиля">
          <div className="text-sm">
            <div className="font-semibold">Досье автомобиля</div>
            <p className="text-muted-foreground">История работ, доверенные лица, документы, оборудование, пробеги и следующее ТО.</p>
          </div>
          <Button asChild size="sm" variant="outline">
            <Link href={`/processings/${CLIENT_DOSSIER_KEY}?vehicle=${id}`}>
              <FolderOpen data-icon="inline-start" />Открыть досье автомобиля
            </Link>
          </Button>
        </section>
      )}
      <VehicleRecommendations key={id} id={id} />
      <VehicleOrders id={id} />
    </div>
  )
}
