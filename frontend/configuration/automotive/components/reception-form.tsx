"use client"

import { OrderRecommendations } from "./recommendations"
import { ServiceActions } from "./service-actions"
import { WorkOrderPartActions } from "./work-order-parts"
import { useMemo } from "react"
import { useSearchParams } from "next/navigation"
import useSWR from "swr"
import AutoForm, { type AutoFormFieldContext } from "@/components/shared/auto-form"
import { LoadError } from "@/components/shared/load-error"
import { FormSkeleton } from "@/components/shared/form-skeleton"
import { Button } from "@/components/ui/button"
import { WorkOrderDetails } from "@/configuration/trade/components/work-order-supply"
import { usePermissions } from "@/hooks/use-permissions"
import { apiFetch } from "@/lib/api"
import { UUID_PATH_PARAM_RE } from "@/lib/api/core"
import { getSessionGeneration } from "@/lib/auth-scope"
import type { EntityFormProps } from "@/lib/entity-registry"
import type { JsonObject } from "@/lib/json-value"
import { optionState } from "@/lib/option-access"
import { useOptionAccess } from "@/stores/useOptionsStore"
import type { WorkshopColumn } from "@/configuration/trade/components/workshop-documents"
import type { RepairKindResponse, VehicleResponse, WorkshopIssueAutomotiveListRow } from "../types/generated/http-contracts"

// The initial catalogs include the working stage and express repair kind.
// The workshop chooses its own walk-in counterparty in that repair kind.
const working = "01960000-0000-7000-8000-000000000102"
const express = "01960000-0000-7000-8000-000000000201"

/** Where the goods went or came from: it stays as it was when the visit moves. */
const places: WorkshopColumn[] = [{
  key: "place", label: "Цех и пост",
  value: (row: WorkshopIssueAutomotiveListRow) => [row.workshop?.name ?? row.department?.name, row.serviceBay?.name].filter(Boolean).join(", "),
}]

function useRepairKind(id?: string) {
  const { has } = usePermissions()
  const path = id && has("catalog:repair_kind:read") ? `/catalog/repair-kinds/${id}` : null
  return useSWR(path && [getSessionGeneration(), path], () => apiFetch<RepairKindResponse>(path!))
}

function useVehicle(id?: string) {
  const { has } = usePermissions()
  const path = id && has("catalog:vehicle:read") ? `/catalog/vehicles/${id}` : null
  return useSWR(path && [getSessionGeneration(), path], () => apiFetch<VehicleResponse>(path!))
}

function Customer({ value, values, onChange, renderDefault }: AutoFormFieldContext) {
  const { has } = usePermissions()
  const kind = useRepairKind(typeof values.repairKindId === "string" ? values.repairKindId : undefined)
  const car = useVehicle(typeof values.vehicleId === "string" ? values.vehicleId : undefined)
  const owner = car.data?.proprietorId
  const walkIn = kind.data?.walkInCustomerId
  return (
    <>
      {renderDefault?.()}
      {owner && owner !== value && (
        <Button type="button" size="sm" variant="link" className="h-6 px-0 mr-3" onClick={() => onChange(owner)}>Владелец авто</Button>
      )}
      {walkIn && walkIn !== value && (
        <Button type="button" size="sm" variant="link" className="h-6 px-0" onClick={() => onChange(walkIn)}>Разовый клиент</Button>
      )}
      {!value && !walkIn && kind.data?.id === express && (
        <p className="mt-1 text-xs text-muted-foreground">
          Выберите покупателя{has("catalog:repair_kind:update") ? " или укажите разового клиента в виде ремонта" : ""}.
        </p>
      )}
    </>
  )
}

/** A visit opens directly in the common work order editor, including the
 * base's permission checks, lines, totals, copy, posting and state history. */
export default function ReceptionForm({ entityName, id }: EntityFormProps) {
  const query = useSearchParams()
  const { loading, has } = usePermissions()
  const state = optionState("auto_service", useOptionAccess())
  const reception = state === "enabled"
  const draft = reception && !id && !query.has("copyFrom") && !query.has("basisId") ? query.get("draft") : null
  const car = useVehicle(draft && UUID_PATH_PARAM_RE.test(draft) ? draft : undefined)
  const kind = useRepairKind(draft === "express" ? express : undefined)
  const initialValues = useMemo((): JsonObject | undefined => {
    if (!draft) return
    const values: JsonObject = {}
    if (car.data && !car.data.deletionMark) {
      values.vehicleId = car.data.id
      if (car.data.proprietorId && has("catalog:counterparty:read")) values.customerId = car.data.proprietorId
    } else if (kind.data && !kind.data.deletionMark) {
      values.repairKindId = kind.data.id
      if (kind.data.walkInCustomerId && has("catalog:counterparty:read")) values.customerId = kind.data.walkInCustomerId
    }
    if (Object.keys(values).length) values.stateId = working
    return values
  }, [car.data, kind.data, draft, has])

  if (state === "options-pending" || (draft && (loading || car.isLoading || kind.isLoading))) return <FormSkeleton variant="document" />
  if (draft && !initialValues?.stateId) {
    const source = draft === "express" ? kind : car
    return <LoadError message={draft === "express" ? "Не удалось открыть вид ремонта для экспресс-заезда." : "Не удалось открыть автомобиль."}
      retry={async () => { await source.mutate() }} />
  }
  return (
    <AutoForm
      entityName={entityName}
      entityType="document"
      routePrefix="work-order"
      id={id}
      initialValues={initialValues}
      renderDraftActions={context => <WorkOrderPartActions {...context} />}
      renderDocumentActions={reception ? context => <><ServiceActions key={context.id} {...context} /><OrderRecommendations key={"advice-" + context.id} {...context} /></> : undefined}
      appendContent={id && <WorkOrderDetails id={id} workshopColumns={reception ? places : undefined} />}
      renderField={(field, context) => {
        if (reception && field.name === "customerId" && !context.readOnly && has("catalog:counterparty:read")) {
          return <Customer {...context} />
        }
      }}
    />
  )
}
