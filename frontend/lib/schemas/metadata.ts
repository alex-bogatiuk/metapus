import { z } from "zod"
import * as Wire from "@/lib/generated/http-contract-schemas"
import type * as Contract from "@/types/generated/http-contracts"

export const entityTypeSchema = z.enum(["catalog", "document", "register", "processing"])
export const registerKindSchema = z.enum(["accumulation", "information"])
export const metadataFieldTypeSchema = z.enum(["string", "text", "integer", "number", "decimal", "boolean", "date", "datetime", "reference", "id", "typed_ref", "enum", "money", "json", "file"])
export const entityActionSchema = Wire.MetadataEntityActionDefSchema.and(z.object({
  scope: z.enum(["item", "collection"]),
  input: z.object({ kind: z.literal("reasonedDecision"), summaryFields: z.array(z.string()).optional(), reasonMaxBytes: z.int().positive() }).optional(),
}))
export const metadataFieldSchema = Wire.MetadataFieldDefSchema.and(z.object({ type: metadataFieldTypeSchema }))
export type MetadataField = z.infer<typeof metadataFieldSchema>
type MetadataAction = z.infer<typeof entityActionSchema>
export type EntitySummary = Omit<Contract.EntitySummaryResponse, "type" | "registerKind" | "actions"> & {
  type: z.infer<typeof entityTypeSchema>
  registerKind?: z.infer<typeof registerKindSchema>
  actions?: MetadataAction[]
}
export const entitySummarySchema: z.ZodType<EntitySummary> = Wire.EntitySummaryResponseSchema.and(z.object({
  type: entityTypeSchema, registerKind: registerKindSchema.optional(), actions: z.array(entityActionSchema).optional(),
}))
export type EntityMetadata = Omit<Contract.EntityMetadataResponse, "type" | "registerKind" | "fields" | "tableParts" | "actions"> & {
  type: z.infer<typeof entityTypeSchema>
  registerKind?: z.infer<typeof registerKindSchema>
  fields: MetadataField[]
  tableParts?: { name: string; label?: string; noCopy?: boolean; fillLabel?: string; columns: MetadataField[]; pickColumns?: MetadataField[] }[]
  actions?: MetadataAction[]
}
export const entityMetadataSchema: z.ZodType<EntityMetadata> = Wire.EntityMetadataResponseSchema.and(z.object({
  type: entityTypeSchema,
  registerKind: registerKindSchema.optional(),
  fields: z.array(metadataFieldSchema),
  tableParts: z.array(z.object({ name: z.string(), label: z.string().optional(), noCopy: z.boolean().optional(), fillLabel: z.string().optional(), columns: z.array(metadataFieldSchema), pickColumns: z.array(metadataFieldSchema).optional() })).optional(),
  actions: z.array(entityActionSchema).optional(),
}))

export const filterFieldTypeSchema = z.enum(["string", "number", "money", "date", "boolean", "reference", "typed_ref", "enum"])
export type MetadataTablePart = NonNullable<EntityMetadata["tableParts"]>[number]
export type FilterFieldMetadata = Omit<Contract.FilterFieldMetadataResponse, "fieldType" | "refFields"> & {
  fieldType: z.infer<typeof filterFieldTypeSchema>
  refFields?: FilterFieldMetadata[]
}
export const filterFieldMetadataSchema: z.ZodType<FilterFieldMetadata> = z.lazy(() => Wire.FilterFieldMetadataResponseSchema.and(z.object({
  fieldType: filterFieldTypeSchema, refFields: z.array(filterFieldMetadataSchema).optional(),
})))
