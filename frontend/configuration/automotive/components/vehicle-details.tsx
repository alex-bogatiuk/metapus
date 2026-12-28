"use client"

import { VehicleRecommendations } from "./recommendations"
import { VehicleOrders } from "./vehicle-orders"

/** What the card of a car shows under its fields. */
export function VehicleDetails({ id }: { id: string }) {
  return (
    <div className="flex flex-col gap-6">
      <VehicleRecommendations key={id} id={id} />
      <VehicleOrders id={id} />
    </div>
  )
}
