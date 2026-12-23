"use client"

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { fieldToInput } from "@/components/shared/auto-form"
import type { BrandDecision, PriceListReport } from "@/configuration/automotive/lib/price-list"
import type { ProcessingMetadata } from "@/lib/api/processings"

interface PriceListBrandsProps {
  meta: ProcessingMetadata
  /** Spellings to decide on; those decided earlier are listed too. */
  unknown: PriceListReport["brands"]
  decisions: BrandDecision[]
  onChange: (decisions: BrandDecision[]) => void
  disabled: boolean
}

/** What each unknown spelling of a brand is: a new brand, an existing one, or lines to skip. */
export function PriceListBrands({ meta, unknown, decisions, onChange, disabled }: PriceListBrandsProps) {
  const field = meta.tableParts.find((part) => part.name === "brands")?.columns.find((column) => column.name === "brandId")
  const listed = new Set(unknown.map((brand) => brand.name))
  const rows = [
    ...unknown,
    ...decisions.filter((decision) => !listed.has(decision.name)).map(({ name }) => ({ name, lines: 0, example: "" })),
  ]
  const set = (name: string, next: BrandDecision | null) =>
    onChange(next ? [...decisions.filter((item) => item.name !== name), next] : decisions.filter((item) => item.name !== name))
  return (
    <div className="max-h-[50vh] overflow-auto rounded-lg border" tabIndex={0} role="region" aria-label="Решения по брендам">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Бренд в прайсе</TableHead>
            <TableHead className="text-right">Строк</TableHead>
            <TableHead>Пример</TableHead>
            <TableHead className="w-56">Решение</TableHead>
            <TableHead className="w-64">Бренд</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((brand) => {
            const decision = decisions.find((item) => item.name === brand.name)
            return (
              <TableRow key={brand.name}>
                <TableCell className="font-medium">{brand.name}</TableCell>
                <TableCell className="text-right tabular-nums">{brand.lines || ""}</TableCell>
                <TableCell className="max-w-56 truncate text-muted-foreground" title={brand.example}>{brand.example}</TableCell>
                <TableCell>
                  <Select
                    disabled={disabled}
                    value={!decision ? "skip" : decision.create ? "create" : "existing"}
                    onValueChange={(value) => set(brand.name, value === "skip" ? null : { name: brand.name, create: value === "create", brandId: null })}
                  >
                    <SelectTrigger className="h-8 w-full" aria-label={`Решение по бренду «${brand.name}»`}><SelectValue /></SelectTrigger>
                    <SelectContent>
                      <SelectItem value="skip">Пропустить строки</SelectItem>
                      <SelectItem value="create">Создать новый бренд</SelectItem>
                      <SelectItem value="existing">Это другой бренд</SelectItem>
                    </SelectContent>
                  </Select>
                </TableCell>
                <TableCell>
                  {field && decision && !decision.create && (
                    <div role="group" aria-label={`Бренд для «${brand.name}»`}>
                      {fieldToInput(field, decision.brandId, (_, value) =>
                        set(brand.name, { ...decision, brandId: typeof value === "string" && value ? value : null }), disabled, false)}
                    </div>
                  )}
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </div>
  )
}
