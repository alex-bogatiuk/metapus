/** The add-on's part of the navigation. */
import { BadgeCheck, FileDown, SpellCheck } from "lucide-react"
import { registerIcons } from "@/lib/entity-icon"
import { registerRouteEntities } from "@/lib/entity-url"
import { registerNavigation, type NavigationContribution } from "@/lib/navigation"
import { registerRouteLabels } from "@/lib/tab-utils"

/** Added to the areas of the base's menu. */
export const automotiveNavigation: NavigationContribution = {
  sections: [
    {
      section: "Закупки и склад",
      groups: [
        { label: "Документы", items: [{ entityKey: "price_list_load", fallback: "Загрузки прайс-листов" }] },
        { label: "Действия", items: [{ entityKey: "processing:load_price_list", fallback: "Загрузка прайсов поставщиков" }] },
        // Synonyms are a section of their brand's card.
        { label: "Справочники", items: [{ entityKey: "part_brand", fallback: "Бренды запчастей" }] },
      ],
    },
  ],
  commands: [
    { id: "nav:part-brands", label: "Бренды запчастей", url: "/catalogs/part-brands", keywords: "бренды запчастей производители марки brands", section: "navigate" },
    { id: "nav:part-brand-synonyms", label: "Синонимы брендов", url: "/catalogs/part-brand-synonyms", keywords: "синонимы брендов написания brand synonyms", section: "navigate" },
    { id: "nav:price-list-loads", label: "Загрузки прайс-листов", url: "/documents/price-list-loads", keywords: "загрузки прайс листов прайсы поставщиков price list", section: "navigate" },
  ],
}

export function registerAutomotiveNavigation(): void {
  registerIcons({ entities: { part_brand: BadgeCheck, part_brand_synonym: SpellCheck, price_list_load: FileDown } })

  registerRouteEntities({ "part-brands": "part_brand", "part-brand-synonyms": "part_brand_synonym", "price-list-loads": "price_list_load" })

  registerRouteLabels({
    entities: {
      "part-brands": "Бренды запчастей",
      "part-brand": "Бренды запчастей",
      "part-brand-synonyms": "Синонимы брендов",
      "part-brand-synonym": "Синонимы брендов",
      "price-list-loads": "Загрузки прайс-листов",
      "price-list-load": "Загрузки прайс-листов",
    },
  })

  registerNavigation(automotiveNavigation)
}
