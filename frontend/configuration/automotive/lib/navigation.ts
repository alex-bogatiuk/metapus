/** The add-on's part of the navigation. The platform lists the loading of price lists among the processings itself. */
import { BadgeCheck, FileDown, SpellCheck } from "lucide-react"
import { registerIcons } from "@/lib/entity-icon"
import { registerRouteEntities } from "@/lib/entity-url"
import { registerNavigation } from "@/lib/navigation"
import { registerRouteLabels } from "@/lib/tab-utils"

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

  registerNavigation({
    sections: [
      {
        section: "Документы",
        groups: [{
          label: "Склад и закупки",
          items: [{ entityKey: "price_list_load", fallback: "Загрузки прайс-листов" }],
        }],
      },
      {
        section: "Справочники",
        groups: [{
          label: "Товары и склады",
          // Synonyms are a section of their brand's card.
          items: [{ entityKey: "part_brand", fallback: "Бренды запчастей" }],
        }],
      },
    ],
    commands: [
      { id: "nav:part-brands", label: "Бренды запчастей", url: "/catalogs/part-brands", keywords: "бренды запчастей производители марки brands", section: "navigate" },
      { id: "nav:part-brand-synonyms", label: "Синонимы брендов", url: "/catalogs/part-brand-synonyms", keywords: "синонимы брендов написания brand synonyms", section: "navigate" },
      { id: "nav:price-list-loads", label: "Загрузки прайс-листов", url: "/documents/price-list-loads", keywords: "загрузки прайс листов прайсы поставщиков price list", section: "navigate" },
    ],
  })
}
