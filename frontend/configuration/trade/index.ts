/**
 * The frontend of the base configuration «Торговля и сервис» (trade). Its
 * catalogs and documents use the platform's generic lists and forms;
 * registerTradeConfiguration adds their contracts, list
 * columns and navigation.
 */
import { registerSymbolColumn } from "@/lib/barcode-scan"
import { matrixColumn } from "./lib/marking"
import { MarkingTraceForm } from "./components/marking-trace"
import { registerProcessingForm } from "@/lib/processing-forms"
import { ClosingDocumentsForm } from "./components/closing-documents"
import { CLOSING_DOCUMENTS_KEY } from "./lib/closing-documents"
import { LABELS_KEY, LabelsForm } from "./components/print-labels"
import { InteractionsForm } from "./components/interactions"
import { ExecutionForm } from "./components/execution"
import { executionKey } from "./lib/execution"
import { ResourceScheduleForm } from "./components/resource-schedule"
import { InvoicePaymentsForm } from "./components/invoice-payments"
import { paymentsKey } from "./lib/invoice-payments"
import { RetailPOSForm } from "./components/retail-pos"
import { SeriesTraceForm } from "./components/series-trace"
import { SupplyForm } from "./components/supply-form"
import { SUPPLY_KEY } from "./components/supply-panel"
import { registerTradeContracts } from "./lib/api/contracts"
import { registerTradeEntities } from "./lib/entity-overlays"
import { registerTradeNavigation } from "./lib/navigation"
import { RESOURCE_SCHEDULE_KEY } from "./lib/resource-schedule"
import { RETAIL_POS_KEY } from "./lib/retail-pos"
import { SERIES_TRACE_KEY } from "./lib/series-trace"
import { registerTradeWidgets } from "./lib/widgets"

export function registerTradeConfiguration(): void {
  registerTradeContracts()
  registerTradeEntities()
  registerTradeNavigation()
  registerTradeWidgets()
  registerProcessingForm("customer_events", InteractionsForm)
  registerProcessingForm(executionKey, ExecutionForm)
  registerProcessingForm(SUPPLY_KEY, SupplyForm)
  registerProcessingForm(LABELS_KEY, LabelsForm)
  registerProcessingForm(RESOURCE_SCHEDULE_KEY, ResourceScheduleForm)
  registerProcessingForm(paymentsKey, InvoicePaymentsForm)
  registerProcessingForm(RETAIL_POS_KEY, RetailPOSForm)
  registerSymbolColumn("markingCodes", matrixColumn)
  registerProcessingForm("marking_trace", MarkingTraceForm)
  registerProcessingForm(SERIES_TRACE_KEY, SeriesTraceForm)
  registerProcessingForm(CLOSING_DOCUMENTS_KEY, ClosingDocumentsForm)
}
