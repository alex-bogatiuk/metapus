/**
 * The frontend of the base configuration «Торговля и сервис» (trade). Its
 * catalogs and documents use the platform's generic lists and forms;
 * registerTradeConfiguration adds their contracts, list
 * columns and navigation.
 */
import { registerProcessingForm } from "@/lib/processing-forms"
import { LABELS_KEY, LabelsForm } from "./components/print-labels"
import { ExecutionForm } from "./components/execution"
import { executionKey } from "./lib/execution"
import { ResourceScheduleForm } from "./components/resource-schedule"
import { SupplyForm } from "./components/supply-form"
import { SUPPLY_KEY } from "./components/supply-panel"
import { registerTradeContracts } from "./lib/api/contracts"
import { registerTradeEntities } from "./lib/entity-overlays"
import { registerTradeNavigation } from "./lib/navigation"
import { RESOURCE_SCHEDULE_KEY } from "./lib/resource-schedule"
import { registerTradeWidgets } from "./lib/widgets"

export function registerTradeConfiguration(): void {
  registerTradeContracts()
  registerTradeEntities()
  registerTradeNavigation()
  registerTradeWidgets()
  registerProcessingForm(executionKey, ExecutionForm)
  registerProcessingForm(SUPPLY_KEY, SupplyForm)
  registerProcessingForm(LABELS_KEY, LabelsForm)
  registerProcessingForm(RESOURCE_SCHEDULE_KEY, ResourceScheduleForm)
}
