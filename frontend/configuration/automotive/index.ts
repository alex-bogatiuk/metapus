/**
 * The frontend of the add-on «Автобизнес» on «Торговля и сервис»: the base
 * configuration registers first (manifest "base"), this after it. The add-on's
 * fields of the base's catalogs and documents (an item's brand and normalized
 * article, a customer order's VIN and mileage) are shown by the base's generic
 * forms and lists from the metadata. Its route table merges their request and
 * response contracts into the base's routes. It adds vehicle reception to
 * work orders and provides the forms for loading price lists.
 */
import { ClientDossierPage } from "./components/client-dossier"
import { AutomotiveInteractionActions } from "./components/interaction-actions"
import { OrderDeskPage } from "./components/order-desk"
import { PartPick } from "./components/part-pick"
import { PartLookup, PartRuleImport, PartRuleOutcome } from "@/configuration/automotive/components/part-rules"
import { PriceListForm } from "@/configuration/automotive/components/price-list-form"
import { PriceListOutcome } from "@/configuration/automotive/components/price-list-outcome"
import { RecommendationsPage } from "@/configuration/automotive/components/recommendations"
import { ServiceAppointmentsPage } from "@/configuration/automotive/components/service-appointments"
import { ServiceRemindersPage } from "@/configuration/automotive/components/service-reminders"
import { registerAutomotiveEntities } from "@/configuration/automotive/lib/entity-overlays"
import { httpRoutes } from "@/configuration/automotive/lib/generated/http-contract-routes"
import { registerAutomotiveNavigation } from "@/configuration/automotive/lib/navigation"
import { CLIENT_DOSSIER_KEY } from "@/configuration/automotive/lib/dossier"
import { ORDER_DESK_KEY } from "@/configuration/automotive/lib/order-desk"
import { PRICE_LIST_KEY } from "@/configuration/automotive/lib/price-list"
import { RECOMMENDATIONS_KEY } from "@/configuration/automotive/lib/recommendations"
import { SERVICE_APPOINTMENTS_KEY } from "@/configuration/automotive/lib/service-appointments"
import { SERVICE_REMINDERS_KEY } from "@/configuration/automotive/lib/service-reminders"
import { registerInteractionActions } from "@/configuration/trade/lib/interactions"
import { registerHTTPRoutes } from "@/lib/http-contracts"
import { registerProcessingForm } from "@/lib/processing-forms"

export function registerAutomotiveConfiguration(): void {
  registerHTTPRoutes(httpRoutes)
  registerAutomotiveEntities()
  registerAutomotiveNavigation()
  registerInteractionActions(AutomotiveInteractionActions)
  registerProcessingForm(CLIENT_DOSSIER_KEY, ClientDossierPage)
  registerProcessingForm(ORDER_DESK_KEY, OrderDeskPage)
  registerProcessingForm("part_pick", PartPick)
  registerProcessingForm("part_lookup", PartLookup)
  registerProcessingForm("load_part_rules", PartRuleImport, PartRuleOutcome)
  registerProcessingForm(PRICE_LIST_KEY, PriceListForm, PriceListOutcome)
  registerProcessingForm(RECOMMENDATIONS_KEY, RecommendationsPage)
  registerProcessingForm(SERVICE_APPOINTMENTS_KEY, ServiceAppointmentsPage)
  registerProcessingForm(SERVICE_REMINDERS_KEY, ServiceRemindersPage)
}
