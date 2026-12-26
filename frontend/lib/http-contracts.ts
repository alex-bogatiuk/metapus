import { z } from "zod"
import { httpRoutes } from "@/lib/generated/http-contract-routes"
import type { HTTPRouteContract } from "@/lib/http-contract-types"
import { jsonObjectSchema, type JsonObject, type JsonValue } from "@/lib/json-value"

type RegisteredRoute = HTTPRouteContract
type IndexedRoute = { contract: RegisteredRoute; segments: string[] }

// Literal segments precede parameters regardless of declaration order.
function indexRoutes(contracts: readonly RegisteredRoute[]): IndexedRoute[] {
  const parameters = (path: string) => path.split("/").filter(part => part.startsWith(":")).length
  return [...contracts].sort((left, right) => parameters(left.path) - parameters(right.path))
    .map(contract => ({ contract, segments: contract.path.split("/") }))
}

const registered = new Set<readonly HTTPRouteContract[]>([httpRoutes])
let routes = indexRoutes(httpRoutes)

const routeKey = (contract: HTTPRouteContract) => `${contract.scope} ${contract.method} ${contract.path}`

/**
 * Adds a configuration's generated route table (its own
 * configuration/<name>/lib/generated/http-contract-routes.ts). Registering the
 * same table again is a no-op; a route both tables declare is an error. A
 * route marked extends (an add-on's fields of a catalog or a document of its
 * base) is
 * merged into the registered route instead, which must exist: the base
 * registers before its add-on.
 */
export function registerHTTPRoutes(table: readonly HTTPRouteContract[]): void {
  if (registered.has(table)) return
  const known = new Map(routes.map(({ contract }) => [routeKey(contract), contract]))
  const duplicate = table.find(contract => !contract.extends && known.has(routeKey(contract)))
  if (duplicate) throw new Error(`HTTP contract ${duplicate.scope} ${duplicate.method} ${duplicate.path} is already registered`)
  const missing = table.find(contract => contract.extends && !known.has(routeKey(contract)))
  if (missing) throw new Error(`HTTP contract ${missing.scope} ${missing.method} ${missing.path} extends a route that is not registered`)
  for (const extension of table.filter(contract => contract.extends)) {
    const key = routeKey(extension)
    known.set(key, extendContract(known.get(key)!, extension))
  }
  routes = indexRoutes([...known.values(), ...table.filter(contract => !contract.extends)])
  registered.add(table)
}

/**
 * The route with an add-on's fields: the request takes the base's fields and
 * the add-on's, each part checked by its own schema; the response is both.
 */
function extendContract(base: RegisteredRoute, extension: HTTPRouteContract): RegisteredRoute {
  const requestParts = { ...base.requestParts }
  const nullablePartFields = { ...base.nullablePartFields }
  const declaredRequestFields = new Set(extension.requestFields ?? [])
  const addedRequestParts = new Set<string>()
  const addedResponseParts = new Set(extension.responseParts ?? [])
  for (const [part, fields] of Object.entries(extension.requestParts ?? {})) {
    if (!base.request) missingPart(base, "request", part)
    if (Object.hasOwn(requestParts, part)) {
      requestParts[part] = [...requestParts[part], ...fields]
      nullablePartFields[part] = [...(nullablePartFields[part] ?? []), ...fields]
    } else {
      if (!declaredRequestFields.has(part) || !extension.requestPartSchemas?.[part]) missingPart(base, "request", part)
      addedRequestParts.add(part)
      requestParts[part] = fields
    }
  }
  for (const part of Object.keys(extension.requestPartSchemas ?? {})) {
    if (!base.request || !Object.hasOwn(requestParts, part)) missingPart(base, "request", part)
  }
  for (const part of Object.keys(extension.responsePartSchemas ?? {})) {
    if (!base.response || (!base.responseParts?.includes(part) && !addedResponseParts.has(part))) missingPart(base, "response", part)
  }

  let request = base.request
  let requestFields = base.requestFields
  if (base.request && (extension.request || extension.requestPartSchemas)) {
    const baseRequest = base.request
    const own = declaredRequestFields
    request = jsonObjectSchema.superRefine((value, ctx) => {
      const baseBody = Object.fromEntries(Object.entries(value).filter(([name]) => !own.has(name)))
      for (const [part, schema] of Object.entries(extension.requestPartSchemas ?? {})) {
        const rows = value[part]
        if (addedRequestParts.has(part)) {
          if (rows !== undefined) checkSchema(z.array(schema), rows, ctx, [part])
          continue
        }
        if (!Array.isArray(rows)) continue
        const fields = new Set(extension.requestParts?.[part] ?? [])
        baseBody[part] = rows.map((row, index) => {
          if (!isRow(row)) return row
          const entries = Object.entries(row)
          checkSchema(schema, Object.fromEntries(entries.filter(([name]) => fields.has(name))), ctx, [part, index])
          return Object.fromEntries(entries.filter(([name]) => !fields.has(name)))
        })
      }
      checkSchema(baseRequest, baseBody, ctx)
      if (extension.request) {
        checkSchema(extension.request, Object.fromEntries(Object.entries(value).filter(([name]) => own.has(name) && !addedRequestParts.has(name))), ctx)
      }
    })
    requestFields = [...(base.requestFields ?? []), ...(extension.requestFields ?? [])]
  }

  let response = base.response
  if (response && extension.response) response = z.intersection(response, extension.response)
  if (response && extension.responseItem) {
    const baseResponse = response
    const itemSchema = extension.responseItem
    response = jsonObjectSchema.superRefine((value, ctx) => {
      checkSchema(baseResponse, value, ctx)
      if (Array.isArray(value.items)) {
        value.items.forEach((item, index) => {
          checkSchema(itemSchema, item, ctx, ["items", index])
        })
      }
    })
  }
  if (response && extension.responsePartSchemas) {
    const baseResponse = response
    response = jsonObjectSchema.superRefine((value, ctx) => {
      const baseBody = { ...value }
      for (const [part, schema] of Object.entries(extension.responsePartSchemas ?? {})) {
        const rows = value[part]
        if (addedResponseParts.has(part)) {
          if (rows !== undefined) checkSchema(z.array(schema), rows, ctx, [part])
          delete baseBody[part]
          continue
        }
        if (!Array.isArray(rows)) continue
        baseBody[part] = rows.map((row, index) => {
          const own = checkSchema(schema, row, ctx, [part, index])
          return isRow(row) && own
            ? Object.fromEntries(Object.entries(row).filter(([name]) => !Object.hasOwn(own, name)))
            : row
        })
      }
      const parsed = checkSchema(baseResponse, baseBody, ctx)
      for (const part of Object.keys(extension.responsePartSchemas ?? {})) {
        const rows = baseBody[part]
        const known = parsed?.[part]
        if (!Array.isArray(rows) || !Array.isArray(known)) continue
        rows.forEach((row, index) => {
          const knownRow = known[index]
          if (!isRow(row) || !isRow(knownRow)) return
          const extra = Object.keys(row).filter(name => !Object.hasOwn(knownRow, name))
          if (extra.length) ctx.addIssue({ code: "unrecognized_keys", keys: extra, path: [part, index] })
        })
      }
    })
  }
  const responseParts = [...(base.responseParts ?? []), ...addedResponseParts]
  return { ...base, request, requestFields, requestParts, nullablePartFields, response, responseParts }
}

function missingPart(route: HTTPRouteContract, direction: "request" | "response", part: string): never {
  throw new Error(`HTTP contract ${route.scope} ${route.method} ${route.path} has no ${direction} part ${part}`)
}

function checkSchema(schema: z.ZodType, value: JsonValue, ctx: z.RefinementCtx, prefix: PropertyKey[] = []): JsonObject | undefined {
  const result = schema.safeParse(value)
  if (!result.success) {
    for (const issue of result.error.issues) ctx.addIssue({ code: "custom", message: issue.message, path: [...prefix, ...issue.path] })
    return undefined
  }
  // Generated document and row schemas project JSON objects to their declared keys.
  if (result.data && typeof result.data === "object" && !Array.isArray(result.data)) return result.data as JsonObject
  return undefined
}

export function isRow(value: JsonValue | undefined): value is JsonObject {
  return value !== null && typeof value === "object" && !Array.isArray(value)
}

export function findHTTPContract(scope: string, method: string, path: string): RegisteredRoute | undefined {
  const segments = path.split("?")[0].replace(/\/$/, "").split("/")
  return routes.find(({ contract, segments: expected }) => contract.scope === scope && contract.method === method &&
    expected.length === segments.length && expected.every((part, index) => part.startsWith(":") ? segments[index].length > 0 : part === segments[index]))?.contract
}

export function requireHTTPContract(scope: string, method: string, path: string): HTTPRouteContract {
  const contract = findHTTPContract(scope, method, path)
  if (!contract) throw new Error(`No HTTP contract for ${scope} ${method} ${path.split("?")[0]}`)
  return contract
}

export function validateHTTPBody(contract: HTTPRouteContract, body: RequestInit["body"]): void {
  if (contract.request) {
    if (typeof body !== "string") throw new Error(`JSON body required for ${contract.method} ${contract.path}`)
    contract.request.parse(JSON.parse(body))
  } else if (body != null) {
    throw new Error(`Body is not supported for ${contract.method} ${contract.path}`)
  }
}

export function projectFormRequest(method: string, path: string, draft: JsonObject, disabledFields: readonly string[] = []): JsonObject {
  const contract = findHTTPContract("api", method, path)
  if (!contract?.request || !contract.requestFields) throw new Error(`No form request contract for ${method} ${path}`)
  // A draft can outlive a change of functional options in another tab.
  const disabled = new Set(disabledFields)
  const payload = Object.fromEntries(contract.requestFields
    .filter(name => !disabled.has(name) && Object.prototype.hasOwnProperty.call(draft, name))
    .map(name => {
      const fields = contract.requestParts?.[name]
      const visible = disabled.size ? fields?.filter(column => !disabled.has(`${name}.${column}`)) : fields
      return [name, projectRows(visible, draft[name], contract.nullablePartFields?.[name])]
    }))
  contract.request.parse(payload)
  return payload
}

// A table part's rows carry response-only values (lineNo, reference displays,
// read-only columns); the request takes only the fields its line contract declares.
function projectRows(fields: readonly string[] | undefined, value: JsonValue, nullable: readonly string[] | undefined): JsonValue {
  if (!fields || !Array.isArray(value)) return value
  const nullableFields = new Set(nullable)
  return value.map(row => isRow(row)
    ? Object.fromEntries(fields.filter(name => row[name] !== undefined && (row[name] !== null || nullableFields.has(name))).map(name => [name, row[name]]))
    : row)
}

/** Fields the form request of method/path accepts; null when no contract is known. */
export function formRequestFieldNames(method: string, path: string): ReadonlySet<string> | null {
  const fields = findHTTPContract("api", method, path)?.requestFields
  return fields ? new Set(fields) : null
}

/**
 * Line fields the form request of method/path accepts for each table part;
 * a part without them is not writable through that request.
 */
export function formRequestParts(method: string, path: string): Readonly<Record<string, readonly string[]>> {
  return findHTTPContract("api", method, path)?.requestParts ?? {}
}

/** Fields the object `name` inside the request of method/path accepts. */
export function requestObjectFields(method: string, path: string, name: string): readonly string[] {
  return findHTTPContract("api", method, path)?.requestObjects?.[name] ?? []
}
