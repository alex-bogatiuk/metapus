import { z } from "zod"
import { processingsApi } from "@/lib/api/processings"
import type { JsonObject } from "@/lib/json-value"

export const CLIENT_DOSSIER_KEY = "client_dossier"

const text = z.string()
const optText = z.string().optional().default("")
const optId = z.string().uuid().nullish()

export const DOC_KIND_LABELS: Record<string, string> = {
  pts: "ПТС / ЭПТС",
  sts: "СТС",
  osago: "ОСАГО",
  kasko: "КАСКО",
  diagnostic_card: "Диагностическая карта",
  service_book: "Сервисная книжка",
  other: "Прочий документ",
}

export const OWNER_SCOPED_DOC_KINDS = new Set(["sts", "osago", "kasko", "other"])

export const CONSENT_LABELS: Record<string, string> = {
  "": "Нет разрешения",
  granted: "Разрешено",
  denied: "Запрещено",
  revoked: "Отозвано",
}

export const CHANNEL_LABELS: Record<string, string> = {
  phone: "Телефон",
  meeting: "Встреча",
  email: "Почта",
  sms: "SMS",
  chat: "Чат",
}

export const INTERACTION_STATE_LABELS: Record<string, string> = {
  open: "В работе",
  done: "Завершено",
  refused: "Отказ",
  cancelled: "Отменено",
}

const customerHitSchema = z.object({
  id: text,
  code: optText,
  name: text,
  phone: optText,
  email: optText,
  inn: optText,
  matchedCar: optText,
})

const vehicleHitSchema = z.object({
  id: text,
  code: optText,
  name: text,
  vin: optText,
  plate: optText,
  ownerId: optId,
  ownerName: optText,
  ownerPhone: optText,
})

export const dossierSearchResultSchema = z.object({
  customers: z.array(customerHitSchema).default([]),
  vehicles: z.array(vehicleHitSchema).default([]),
})

const customerProfileSchema = z.object({
  id: text,
  code: optText,
  name: text,
  fullName: optText,
  inn: optText,
  phone: optText,
  email: optText,
  contactPerson: optText,
})

export const vehicleSummarySchema = z.object({
  id: text,
  code: optText,
  name: text,
  vin: optText,
  plate: optText,
  make: optText,
  model: optText,
  trim: optText,
  year: z.number().optional().default(0),
  color: optText,
  mileage: z.number().optional().default(0),
  warrantyUntil: text.nullish(),
  nextServiceDate: text.nullish(),
  nextServiceMileage: z.number().optional().default(0),
  nextServiceNote: optText,
  version: z.number().optional().default(1),
})

export const trusteeSchema = z.object({
  id: text,
  counterpartyId: text,
  vehicleId: optId,
  vehicleName: optText,
  fullName: text,
  phone: optText,
  email: optText,
  relation: optText,
  authorityDoc: optText,
  validFrom: text.nullish(),
  validUntil: text.nullish(),
  active: z.boolean(),
  notes: optText,
  version: z.number(),
})

export const vehicleDocumentSchema = z.object({
  id: text,
  vehicleId: text,
  counterpartyId: optId,
  kind: text,
  kindLabel: optText,
  vehicleName: optText,
  number: text,
  issuer: optText,
  issuedAt: text.nullish(),
  validUntil: text.nullish(),
  notes: optText,
  active: z.boolean(),
  version: z.number(),
})

export const equipmentSchema = z.object({
  id: text,
  vehicleId: text,
  vehicleName: optText,
  name: text,
  category: optText,
  serialNumber: optText,
  installedAt: text.nullish(),
  warrantyUntil: text.nullish(),
  workOrderId: optId,
  workOrderNumber: optText,
  notes: optText,
  active: z.boolean(),
  version: z.number(),
})

const visitLineSchema = z.object({
  role: text,
  itemId: text,
  itemName: optText,
  quantity: z.union([z.string(), z.number()]).transform(String),
  unit: optText,
  price: optText,
  total: optText,
})

export const workVisitSchema = z.object({
  orderId: optId,
  number: optText,
  date: text,
  vehicleId: text,
  vehicleName: optText,
  mileage: z.number().optional().default(0),
  repairKind: optText,
  state: optText,
  status: optText,
  customerId: optId,
  customer: optText,
  payer: optText,
  contract: optText,
  totalAmount: optText,
  currency: optText,
  previousOwner: z.boolean().default(false),
  works: z.array(visitLineSchema).default([]),
  parts: z.array(visitLineSchema).default([]),
})

const contactViewSchema = z.object({
  id: text,
  organizationId: text,
  organization: optText,
  customerId: text,
  principal: z.boolean(),
  name: optText,
  phone: optText,
  email: optText,
  preferred: optText,
  phoneConsent: optText,
  emailConsent: optText,
  smsConsent: optText,
  version: z.number(),
})

const interactionSummarySchema = z.object({
  id: text,
  createdAt: text,
  organization: optText,
  channel: text,
  state: text,
  subject: optText,
  employee: optText,
  person: optText,
  goal: optText,
  dueAt: text.nullish(),
  result: optText,
  refusal: optText,
  repairRequestId: optId,
  repairRequest: optText,
})

const dossierDocSchema = z.object({
  kind: text,
  kindLabel: text,
  id: text,
  number: optText,
  date: text,
  status: optText,
  totalAmount: optText,
  currency: optText,
  url: text,
})

const docLinkSchema = z.object({ label: text, url: optText })

const recommendationSchema = z.object({
  id: text,
  state: text,
  stateLabel: text,
  vehicle: docLinkSchema.nullish(),
  item: optText,
  description: optText,
  quantity: z.union([z.string(), z.number()]).transform(String),
  done: z.union([z.string(), z.number()]).transform(String),
  urgent: z.boolean(),
  since: optText,
  source: docLinkSchema,
  document: docLinkSchema.nullish(),
  refusalReason: optText,
})

const contractSummarySchema = z.object({
  id: text,
  code: optText,
  name: text,
  type: optText,
  currency: optText,
})

const settlementSchema = z.object({
  organizationId: text,
  organization: optText,
  contractId: optId,
  contract: optText,
  currency: optText,
  kind: text,
  amount: text,
})

const historyMilestoneSchema = z.object({
  period: text,
  plate: optText,
  mileage: z.number().optional().default(0),
  proprietorId: optId,
  proprietor: optText,
  previousOwner: z.boolean().default(false),
})

export const customerDossierSchema = z.object({
  profile: customerProfileSchema,
  vehicles: z.array(vehicleSummarySchema).default([]),
  trustees: z.array(trusteeSchema).default([]),
  vehicleDocuments: z.array(vehicleDocumentSchema).default([]),
  equipment: z.array(equipmentSchema).default([]),
  contacts: z.array(contactViewSchema).default([]),
  interactions: z.array(interactionSummarySchema).default([]),
  documents: z.array(dossierDocSchema).default([]),
  workHistory: z.array(workVisitSchema).default([]),
  recommendations: z.array(recommendationSchema).default([]),
  contracts: z.array(contractSummarySchema).default([]),
  settlements: z.array(settlementSchema).default([]),
  serviceEnabled: z.boolean().default(false),
  schedulingEnabled: z.boolean().default(false),
})

export const vehicleDossierSchema = z.object({
  vehicle: vehicleSummarySchema,
  owner: customerProfileSchema.nullish(),
  history: z.array(historyMilestoneSchema).default([]),
  trustees: z.array(trusteeSchema).default([]),
  documents: z.array(vehicleDocumentSchema).default([]),
  equipment: z.array(equipmentSchema).default([]),
  workHistory: z.array(workVisitSchema).default([]),
  recommendations: z.array(recommendationSchema).default([]),
  serviceEnabled: z.boolean().default(false),
  schedulingEnabled: z.boolean().default(false),
})

export const eventTransitionSchema = z.object({
  eventId: text,
  state: text,
  serviceEnabled: z.boolean(),
  canCreate: z.boolean(),
  repairRequestId: optId,
  repairRequest: optText,
  alreadyLinked: z.boolean(),
  clientName: optText,
  phone: optText,
  subject: optText,
  customerId: optId,
  advisorId: optId,
  vehicles: z.array(vehicleSummarySchema).default([]),
})

const receiptSchema = z.object({ id: text, number: optText })

export type DossierSearchResult = z.infer<typeof dossierSearchResultSchema>
export type CustomerDossier = z.infer<typeof customerDossierSchema>
export type VehicleDossier = z.infer<typeof vehicleDossierSchema>
export type EventTransitionStatus = z.infer<typeof eventTransitionSchema>
export type VehicleSummary = z.infer<typeof vehicleSummarySchema>
export type Trustee = z.infer<typeof trusteeSchema>
export type VehicleDocument = z.infer<typeof vehicleDocumentSchema>
export type InstalledEquipment = z.infer<typeof equipmentSchema>
export type WorkVisit = z.infer<typeof workVisitSchema>

export async function searchDossier(query: string): Promise<DossierSearchResult> {
  const res = await processingsApi.preview(CLIENT_DOSSIER_KEY, "search", { query })
  return dossierSearchResultSchema.parse(res.data)
}

export async function fetchCustomerDossier(customerId: string): Promise<CustomerDossier> {
  const res = await processingsApi.preview(CLIENT_DOSSIER_KEY, "customer", { customerId })
  return customerDossierSchema.parse(res.data)
}

export async function fetchVehicleDossier(vehicleId: string): Promise<VehicleDossier> {
  const res = await processingsApi.preview(CLIENT_DOSSIER_KEY, "vehicle", { vehicleId })
  return vehicleDossierSchema.parse(res.data)
}

export async function fetchEventTransition(eventId: string): Promise<EventTransitionStatus> {
  const res = await processingsApi.preview(CLIENT_DOSSIER_KEY, "event_status", { eventId })
  return eventTransitionSchema.parse(res.data)
}

export async function createRequestFromEvent(params: JsonObject) {
  const res = await processingsApi.run(CLIENT_DOSSIER_KEY, "create_request", params)
  return receiptSchema.parse(res.result?.data)
}

export async function saveTrustee(params: JsonObject) {
  const res = await processingsApi.run(CLIENT_DOSSIER_KEY, "save_trustee", params)
  return receiptSchema.parse(res.result?.data)
}

export async function saveVehicleDocument(params: JsonObject) {
  const res = await processingsApi.run(CLIENT_DOSSIER_KEY, "save_vehicle_document", params)
  return receiptSchema.parse(res.result?.data)
}

export async function saveEquipment(params: JsonObject) {
  const res = await processingsApi.run(CLIENT_DOSSIER_KEY, "save_equipment", params)
  return receiptSchema.parse(res.result?.data)
}

export async function saveNextService(params: JsonObject) {
  const res = await processingsApi.run(CLIENT_DOSSIER_KEY, "set_next_service", params)
  return receiptSchema.parse(res.result?.data)
}

export function formatMoneyMinor(minor: string, currency?: string): string {
  if (!minor) return "—"
  const num = Number(minor)
  if (!Number.isFinite(num)) return minor
  const formatted = (num / 100).toLocaleString("ru-RU", { minimumFractionDigits: 2, maximumFractionDigits: 2 })
  return currency ? `${formatted} ${currency}` : formatted
}

export function formatShortDate(value?: string | null): string {
  if (!value) return "—"
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return value
  return d.toLocaleDateString("ru-RU")
}

export function formatDateTime(value?: string | null): string {
  if (!value) return "—"
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return value
  return d.toLocaleString("ru-RU", { dateStyle: "short", timeStyle: "short" })
}
