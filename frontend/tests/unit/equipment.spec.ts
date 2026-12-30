import { expect, test } from "@playwright/test"
import { ApiError, parseRetryAfterMs } from "../../lib/api/core"
import {
  buildAgentPairingCommands,
  buildWorkplaceUpdatePayload,
  CheckIdempotencyTracker,
  classifyEquipmentError,
  computeNextPollDelayMs,
  describeAgentConnectivity,
  describeJobStatus,
  isTerminalJobStatus,
  MAX_POLL_BACKOFF_MS,
  readSavedWorkplaceId,
  resolvePostCancelTerminalNotice,
  resolveTrustedAgentServerOrigin,
  writeSavedWorkplaceId,
} from "../../lib/equipment"
import { transitionScope } from "../../lib/auth-scope"
import type { EquipmentWorkplace } from "../../types/generated/http-contracts"

const baseWorkplace: EquipmentWorkplace = {
  id: "0196ccfb-e149-7be6-90f3-b3f50e5c9701",
  organizationId: "0196ccfb-e149-7be6-90f3-b3f50e5c9702",
  code: "POS-01",
  name: "Магазин № 1 · Касса № 1",
  version: 3,
  enabled: true,
  online: false,
}

test("parseRetryAfterMs handles delta-seconds, HTTP-dates and invalid inputs", () => {
  expect(parseRetryAfterMs("5")).toBe(5000)
  expect(parseRetryAfterMs("0")).toBe(0)
  expect(parseRetryAfterMs("  12  ")).toBe(12000)
  const now = Date.UTC(2026, 11, 30, 12, 0, 0)
  expect(parseRetryAfterMs("Wed, 30 Dec 2026 12:00:08 GMT", now)).toBe(8000)
  expect(parseRetryAfterMs("Wed, 30 Dec 2026 11:59:50 GMT", now)).toBe(0)
  expect(parseRetryAfterMs(null)).toBeUndefined()
  expect(parseRetryAfterMs("")).toBeUndefined()
  expect(parseRetryAfterMs("invalid-date")).toBeUndefined()
})

test("describeAgentConnectivity separates unpaired, pending, never_seen, online and offline", () => {
  expect(describeAgentConnectivity(baseWorkplace, true).kind).toBe("unpaired")
  expect(
    describeAgentConnectivity(
      { ...baseWorkplace, pending: { pairingId: "p1", agentId: "a1", checkId: "ABCDE12345", status: "pending" } },
      true,
    ).kind,
  ).toBe("pending")
  expect(
    describeAgentConnectivity({ ...baseWorkplace, agentId: "a1" }, true),
  ).toMatchObject({ kind: "never_seen", label: "Контакта ещё не было" })
  expect(
    describeAgentConnectivity(
      { ...baseWorkplace, agentId: "a1", online: true, lastSeen: "2026-12-30T10:00:00Z", agentVersion: "0.2.0" },
      true,
    ),
  ).toMatchObject({ kind: "online", label: "Агент на связи" })
  expect(
    describeAgentConnectivity(
      { ...baseWorkplace, agentId: "a1", online: false, lastSeen: "2026-12-30T09:00:00Z", agentVersion: "0.2.0" },
      false,
    ),
  ).toMatchObject({ kind: "offline", label: "Агент недоступен" })
})

test("describeJobStatus distinguishes cancelRequested, status_read offline vs transport failure, and D01 marking", () => {
  expect(isTerminalJobStatus("queued")).toBe(false)
  expect(isTerminalJobStatus("claimed")).toBe(false)
  expect(isTerminalJobStatus("running")).toBe(false)
  expect(isTerminalJobStatus("succeeded")).toBe(true)
  expect(isTerminalJobStatus("failed")).toBe(true)
  expect(isTerminalJobStatus("expired")).toBe(true)
  expect(isTerminalJobStatus("cancelled")).toBe(true)

  expect(describeJobStatus({ status: "running", cancelRequested: false }).label).toBe("Выполняется")
  expect(describeJobStatus({ status: "running", cancelRequested: true }).label).toBe("Запрошена отмена")

  // status_read + offline is a reliable device state read, NOT a transport error!
  const offlineRead = describeJobStatus({ status: "succeeded", resultCode: "status_read", deviceState: "offline" })
  expect(offlineRead.label).toContain("Не в сети")
  expect(offlineRead.tone).toBe("secondary")
  expect(offlineRead.summary).toContain("достоверно прочитано")

  expect(describeJobStatus({ status: "succeeded", resultCode: "status_read", deviceState: "ready" }).label).toContain("Готово")
  expect(describeJobStatus({ status: "succeeded", resultCode: "status_read", deviceState: "busy" }).label).toContain("Занято")
  expect(describeJobStatus({ status: "failed", resultCode: "unavailable" }).label).toBe("Устройство не отвечает")
  expect(describeJobStatus({ status: "failed", resultCode: "timeout" }).label).toBe("Тайм-аут устройства")
  expect(describeJobStatus({ status: "failed", resultCode: "lease_expired" }).label).toBe("Потеряна попытка")
  expect(describeJobStatus({ status: "expired", resultCode: "start_deadline" }).label).toBe("Срок запуска истёк")
  expect(describeJobStatus({ status: "cancelled" }).label).toBe("Отменено")

  const marking = describeJobStatus({
    status: "succeeded",
    resultCode: "marking_checked",
    marking: { source: "emulator.local", decision: "deny", reference: "ref-1", checkedAt: "2026-12-30T10:00:00Z" },
  })
  expect(marking.summary).toContain("локальный модуль")
  expect(marking.summary).toContain("отклонено")
})

test("buildAgentPairingCommands never embeds one-time code and enforces HTTPS origin", () => {
  expect(resolveTrustedAgentServerOrigin("https://erp.example.test:8443/api/v1")).toEqual({
    origin: "https://erp.example.test:8443",
    isPlaceholder: false,
  })
  expect(resolveTrustedAgentServerOrigin("http://localhost:8080/api/v1", "http://localhost:3000")).toEqual({
    origin: "https://<доверенный-адрес-сервера>",
    isPlaceholder: true,
  })
  const cmds = buildAgentPairingCommands({
    serverOrigin: "https://erp.example.test:8443/",
    tenantId: "t-1",
    pairingId: "p-1",
  })
  expect(cmds.pair).toBe('metapus-agent pair -server "https://erp.example.test:8443" -tenant "t-1" -pairing "p-1"')
  expect(cmds.pair).not.toContain("-code")
  expect(cmds.console).toContain("-emulator")
})

test("buildWorkplaceUpdatePayload preserves immutable organizationId and deduplicates full userIds", () => {
  const payload = buildWorkplaceUpdatePayload(baseWorkplace, {
    code: "  POS-01A ",
    name: "  Касса 1А  ",
    enabled: false,
    userIds: ["u-1", "u-2", "u-1", ""],
  })
  expect(payload).toEqual({
    organizationId: baseWorkplace.organizationId,
    code: "POS-01A",
    name: "Касса 1А",
    enabled: false,
    version: 3,
    userIds: ["u-1", "u-2"],
  })

  const emptyUsers = buildWorkplaceUpdatePayload(baseWorkplace, {
    code: "POS-01",
    name: "Касса 1",
    enabled: true,
    userIds: [],
  })
  expect(emptyUsers.userIds).toEqual([])
})

test("CheckIdempotencyTracker retains key on network/5xx/429, resets on 202 and 409 conflict", () => {
  let seq = 0
  const tracker = new CheckIdempotencyTracker(() => `key-${++seq}`)
  const target = { workplaceId: "w1", deviceId: "d1", bindingVersion: 1, settingsVersion: 2 }

  const k1 = tracker.acquire(target)
  expect(k1).toBe("key-1")
  expect(tracker.hasPendingFor(target)).toBe(true)

  // Network error retains the same key for retry
  expect(tracker.onError(new TypeError("Failed to fetch"))).toEqual({ retained: true, versionConflict: false })
  expect(tracker.acquire(target)).toBe("key-1")

  // 503 retains the same key
  expect(tracker.onError(new ApiError(503, "Service Unavailable"))).toEqual({ retained: true, versionConflict: false })
  expect(tracker.acquire(target)).toBe("key-1")

  // 409 IDEMPOTENCY_IN_PROGRESS retains the same key
  expect(
    tracker.onError(new ApiError(409, "Conflict", JSON.stringify({ code: "IDEMPOTENCY_IN_PROGRESS" }))),
  ).toEqual({ retained: true, versionConflict: false })
  expect(tracker.acquire(target)).toBe("key-1")

  // 409 version conflict clears key so operator must re-confirm target
  expect(
    tracker.onError(new ApiError(409, "Conflict", JSON.stringify({ code: "CONFLICT", message: "версия устарела" }))),
  ).toEqual({ retained: false, versionConflict: true })
  const k2 = tracker.acquire({ ...target, settingsVersion: 3 })
  expect(k2).toBe("key-2")

  // Accepted releases key; deliberate next check gets a fresh key
  tracker.onAccepted()
  expect(tracker.hasPendingFor({ ...target, settingsVersion: 3 })).toBe(false)
  expect(tracker.acquire({ ...target, settingsVersion: 3 })).toBe("key-3")
})

test("computeNextPollDelayMs respects Retry-After and caps exponential backoff", () => {
  const err429 = new ApiError(429, "Too Many Requests", undefined, 7000)
  expect(computeNextPollDelayMs(1500, 1, err429)).toBe(7000)
  expect(computeNextPollDelayMs(1500, 0)).toBe(1500)
  expect(computeNextPollDelayMs(1500, 2)).toBe(6000)
  expect(computeNextPollDelayMs(1500, 10)).toBe(MAX_POLL_BACKOFF_MS)
})

test("classifyEquipmentError distinguishes option disabled, dispatch disabled, step-up cancel, 403, 404, 409 and network", () => {
  expect(
    classifyEquipmentError(new ApiError(409, "Conflict", JSON.stringify({ code: "OPTION_DISABLED", message: "Опция выключена" }))).kind,
  ).toBe("option_disabled")
  expect(
    classifyEquipmentError(new ApiError(409, "Conflict", JSON.stringify({ message: "Выдача заданий оборудования отключена на сервере" }))).kind,
  ).toBe("dispatch_disabled")
  expect(
    classifyEquipmentError(new ApiError(403, "Forbidden", JSON.stringify({ code: "STEP_UP_REQUIRED" }))).kind,
  ).toBe("forbidden")
  expect(classifyEquipmentError(new ApiError(404, "Not Found")).kind).toBe("not_found")
  expect(classifyEquipmentError(new ApiError(409, "Conflict")).kind).toBe("conflict")
  expect(classifyEquipmentError(new TypeError("Failed to fetch")).kind).toBe("network")
})

test("workplace selection preference is scoped by tenant and principal and cleared on scope reset", () => {
  const store = new Map<string, string>()
  Object.defineProperty(globalThis, "localStorage", {
    configurable: true,
    value: {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => store.set(k, v),
      removeItem: (k: string) => store.delete(k),
      clear: () => store.clear(),
      key: (i: number) => [...store.keys()][i] ?? null,
      get length() { return store.size },
    },
  })
  // Make Object.keys(localStorage) work as auth-scope.ts expects
  const proxy = new Proxy(store, {
    get(target, prop) {
      if (prop === "getItem") return (k: string) => target.get(k) ?? null
      if (prop === "setItem") return (k: string, v: string) => target.set(k, v)
      if (prop === "removeItem") return (k: string) => target.delete(k)
      if (prop === "length") return target.size
      return target.get(String(prop))
    },
    ownKeys: (target) => [...target.keys()],
    getOwnPropertyDescriptor: (target, prop) =>
      target.has(String(prop)) ? { enumerable: true, configurable: true, value: target.get(String(prop)) } : undefined,
  })
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: proxy })

  writeSavedWorkplaceId("t1", "u1", "wp-1")
  writeSavedWorkplaceId("t2", "u1", "wp-2")
  expect(readSavedWorkplaceId("t1", "u1")).toBe("wp-1")
  expect(readSavedWorkplaceId("t2", "u1")).toBe("wp-2")
  expect(readSavedWorkplaceId("t1", "u2")).toBeNull()

  transitionScope({ tenantId: "t2", principalId: "u2", sessionId: "s2", userVersion: "1", policyVersion: "1" })
  expect(readSavedWorkplaceId("t1", "u1")).toBeNull()
  expect(readSavedWorkplaceId("t2", "u1")).toBeNull()
})

test("resolvePostCancelTerminalNotice avoids stale waiting message once job finishes", () => {
  expect(resolvePostCancelTerminalNotice("cancelled")).toContain("отменено")
  expect(resolvePostCancelTerminalNotice("succeeded")).toContain("подтверждённый результат")
  expect(resolvePostCancelTerminalNotice("failed")).toBeNull()
  expect(resolvePostCancelTerminalNotice("expired")).toBeNull()
})
