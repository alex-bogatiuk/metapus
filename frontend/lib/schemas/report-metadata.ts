import { z } from "zod"
import { MetadataHierarchyRuleSchema } from "@/lib/generated/http-contract-schemas"
import { jsonObjectSchema, jsonValueSchema } from "@/lib/json-value"
import type { FieldTreeNode, ReportMeta } from "@/types/report-meta"
import type { ReportDrillDownResponse, ReportMetadataResponse } from "@/types/generated/http-contracts"

const allowedRefTypes = z.array(z.object({name:z.string(), label:z.string(), category:z.enum(["catalog","document"]), route:z.string()})).optional()
const moneySources = z.object({ amountType: z.literal("raw").optional(), currencyId: z.string().min(1), currencyCode: z.string().min(1), decimalPlaces: z.string().min(1) })
const enumValue = z.object({ value: z.string(), label: z.string() })
const fieldTreeNode: z.ZodType<FieldTreeNode> = z.lazy(() => z.object({
    key: z.string(), name: z.string(), label: z.string(), type: z.string(), kind: z.string(),
    children: z.array(fieldTreeNode).optional(), sortable: z.boolean().optional(), filterOnly: z.boolean().optional(), refRoute: z.string().optional(), refCategory: z.enum(["catalog", "document"]).optional(), refPresentation: z.string().min(1).optional(), refHierarchy: MetadataHierarchyRuleSchema.optional(), allowedRefTypes, enumValues: z.array(enumValue).optional(),
}).refine(node => node.type !== "ref" || !!node.refPresentation, {
    path: ["refPresentation"], message: "Не задано поле представления ссылки",
}))

const columnSchema = z.object({
    key: z.string(), label: z.string(), type: z.enum(["string", "quantity", "money", "date", "typed_ref", "reference", "boolean"]), money: moneySources.optional(),
    align: z.enum(["left", "center", "right"]).optional(), sortable: z.boolean().optional(), defaultHidden: z.boolean().optional(),
    format: z.enum(["number", "currency", "percent"]).optional(), refIdKey: z.string().optional(), refRoute: z.string().optional(), refCategory: z.enum(["catalog", "document"]).optional(), allowedRefTypes,
})

// Empty metadata collections are omitted by Go JSON v2. Normalize them before
// the UI reads defaults, grouping or totals; closed controls still use enums.
export const reportMetadataSchema = z.object({
    key: z.string(), name: z.string(), description: z.string().optional(),
    filters: z.array(z.object({ key: z.string(), type: z.enum(["date", "period", "reference", "boolean", "enum", "string"]), label: z.string(), required: z.boolean().optional(), ref: z.string().optional(), multi: z.boolean().optional(), default: jsonValueSchema.optional() })),
    columns: z.array(columnSchema),
    groupBy: z.array(z.object({ key: z.string(), label: z.string(), defaultActive: z.boolean().optional() })).default([]),
    totals: z.array(z.object({ column: z.string(), func: z.enum(["sum", "count", "avg", "min", "max"]), label: z.string().optional(), money: moneySources.optional() })).default([]),
    exportFormats: z.array(z.string()).default([]),
    defaultSort: z.object({ column: z.string(), direction: z.enum(["asc", "desc"]) }).optional(), availableFields: z.array(fieldTreeNode),
    drillDown: z.object({ columns: z.array(z.string()), dimensions: z.array(z.string()) }).optional(),
}) satisfies z.ZodType<ReportMeta> & z.ZodType<ReportMetadataResponse>

/** The movements behind a sum of a register report. */
export const reportDrillDownSchema = z.object({
    columns: z.array(columnSchema), items: z.array(jsonObjectSchema), totalItems: z.int().nonnegative(), total: z.string(), version: z.string(),
}) satisfies z.ZodType<ReportDrillDownResponse>
export type ReportDrillDown = z.infer<typeof reportDrillDownSchema>
