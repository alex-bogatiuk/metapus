/**
 * The frontend of the base configuration «Торговля и сервис» (trade). Its
 * catalogs and documents use the platform's generic lists and forms;
 * registerTradeConfiguration adds their contracts, list
 * columns and navigation.
 */
import { registerTradeContracts } from "./lib/api/contracts"
import { registerTradeEntities } from "./lib/entity-overlays"
import { registerTradeNavigation } from "./lib/navigation"
import { registerTradeWidgets } from "./lib/widgets"

export function registerTradeConfiguration(): void {
  registerTradeContracts()
  registerTradeEntities()
  registerTradeNavigation()
  registerTradeWidgets()
}
