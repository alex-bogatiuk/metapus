/**
 * The frontend of the add-on «Автобизнес» on «Торговля и сервис»: the base
 * configuration registers first (manifest "base"), this after it. The add-on's
 * fields of the base's catalogs and documents (an item's brand and normalized
 * article, a customer order's VIN and mileage) are shown by the base's generic
 * forms and lists from the metadata. Its route table merges their request and
 * response contracts into the base's routes. It adds vehicle reception to
 * work orders and provides the forms for loading price lists.
 */
import { PartPick } from "./components/part-pick"
import { PartLookup, PartRuleImport, PartRuleOutcome } from "@/configuration/automotive/components/part-rules"
import { PriceListForm } from "@/configuration/automotive/components/price-list-form"
import { PriceListOutcome } from "@/configuration/automotive/components/price-list-outcome"
import { RecommendationsPage } from "@/configuration/automotive/components/recommendations"
import { registerAutomotiveEntities } from "@/configuration/automotive/lib/entity-overlays"
import { httpRoutes } from "@/configuration/automotive/lib/generated/http-contract-routes"
import { registerAutomotiveNavigation } from "@/configuration/automotive/lib/navigation"
import { PRICE_LIST_KEY } from "@/configuration/automotive/lib/price-list"
import { RECOMMENDATIONS_KEY } from "@/configuration/automotive/lib/recommendations"
import { registerHTTPRoutes } from "@/lib/http-contracts"
import { registerProcessingForm } from "@/lib/processing-forms"

export function registerAutomotiveConfiguration(): void {
  registerHTTPRoutes(httpRoutes)
  registerAutomotiveEntities()
  registerAutomotiveNavigation()
  registerProcessingForm("part_pick", PartPick)
  registerProcessingForm("part_lookup", PartLookup)
  registerProcessingForm("load_part_rules", PartRuleImport, PartRuleOutcome)
  registerProcessingForm(PRICE_LIST_KEY, PriceListForm, PriceListOutcome)
  registerProcessingForm(RECOMMENDATIONS_KEY, RecommendationsPage)
}
