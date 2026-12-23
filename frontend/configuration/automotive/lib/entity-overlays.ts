/** Entity overlays of the add-on: which columns its lists start with. */
import { registerEntityOverlays, type EntityOverlay } from "@/lib/entity-registry-defaults"

const overlays: Record<string, EntityOverlay> = {
  PartBrand: { defaultVisibleKeys: ["code", "name", "country", "original", "quality"] },
  PartBrandSynonym: { defaultVisibleKeys: ["name", "owner"] },
  PriceListLoad: { defaultVisibleKeys: ["number", "date", "supplier", "author", "fileName", "added", "changed", "removed", "skipped"] },
}

export function registerAutomotiveEntities(): void {
  registerEntityOverlays(overlays)
}
