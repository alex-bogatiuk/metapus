import { apiFetch, assertUuidPathParam, idempotencyHeaders } from "./core"
import type {
  EquipmentAccepted,
  EquipmentApproval,
  EquipmentCancel,
  EquipmentDeviceDecision,
  EquipmentDeviceList,
  EquipmentJob,
  EquipmentJobList,
  EquipmentPairingCode,
  EquipmentProbeRequest,
  EquipmentUserList,
  EquipmentWorkplace,
  EquipmentWorkplaceList,
  EquipmentWorkplaceRequest,
  EquipmentWorkplaceUpdate,
} from "@/types/generated/http-contracts"

export interface EquipmentRequestOptions {
  signal?: AbortSignal
}

export const equipmentApi = {
  listWorkplaces: (opts?: EquipmentRequestOptions) =>
    apiFetch<EquipmentWorkplaceList>("/equipment/workplaces", { signal: opts?.signal }),

  getWorkplace: (id: string, opts?: EquipmentRequestOptions) =>
    apiFetch<EquipmentWorkplace>(`/equipment/workplaces/${assertUuidPathParam(id, "workplaceId")}`, {
      signal: opts?.signal,
    }),

  createWorkplace: (data: EquipmentWorkplaceRequest) =>
    apiFetch<EquipmentWorkplace>("/equipment/workplaces", {
      method: "POST",
      body: JSON.stringify(data),
    }),

  updateWorkplace: (id: string, data: EquipmentWorkplaceUpdate) =>
    apiFetch<EquipmentWorkplace>(`/equipment/workplaces/${assertUuidPathParam(id, "workplaceId")}`, {
      method: "PUT",
      body: JSON.stringify(data),
    }),

  listUsers: (params?: { search?: string; ids?: string[] }, opts?: EquipmentRequestOptions) => {
    const qs = new URLSearchParams()
    if (params?.search?.trim()) qs.set("search", params.search.trim())
    if (params?.ids && params.ids.length > 0) {
      qs.set("ids", params.ids.map((id) => assertUuidPathParam(id, "userId")).join(","))
    }
    const suffix = qs.toString() ? `?${qs.toString()}` : ""
    return apiFetch<EquipmentUserList>(`/equipment/users${suffix}`, { signal: opts?.signal })
  },

  issuePairing: (workplaceId: string) =>
    apiFetch<EquipmentPairingCode>(
      `/equipment/workplaces/${assertUuidPathParam(workplaceId, "workplaceId")}/pairings`,
      { method: "POST" },
    ),

  approvePairing: (pairingId: string, data: EquipmentApproval) =>
    apiFetch<void>(`/equipment/pairings/${assertUuidPathParam(pairingId, "pairingId")}/approve`, {
      method: "POST",
      body: JSON.stringify(data),
    }),

  revokeAgent: (agentId: string) =>
    apiFetch<void>(`/equipment/agents/${assertUuidPathParam(agentId, "agentId")}/revoke`, {
      method: "POST",
    }),

  listDevices: (workplaceId: string, opts?: EquipmentRequestOptions) =>
    apiFetch<EquipmentDeviceList>(
      `/equipment/workplaces/${assertUuidPathParam(workplaceId, "workplaceId")}/devices`,
      { signal: opts?.signal },
    ),

  approveDevice: (deviceId: string, data: EquipmentDeviceDecision) =>
    apiFetch<void>(`/equipment/devices/${assertUuidPathParam(deviceId, "deviceId")}/approve`, {
      method: "POST",
      body: JSON.stringify(data),
    }),

  disableDevice: (deviceId: string, data: EquipmentDeviceDecision) =>
    apiFetch<void>(`/equipment/devices/${assertUuidPathParam(deviceId, "deviceId")}/disable`, {
      method: "POST",
      body: JSON.stringify(data),
    }),

  checkDevice: (deviceId: string, data: EquipmentProbeRequest, idempotencyKey: string, opts?: EquipmentRequestOptions) =>
    apiFetch<EquipmentAccepted>(`/equipment/devices/${assertUuidPathParam(deviceId, "deviceId")}/check`, {
      method: "POST",
      body: JSON.stringify(data),
      headers: idempotencyHeaders(idempotencyKey),
      signal: opts?.signal,
    }),

  listJobs: (workplaceId: string, after?: string, opts?: EquipmentRequestOptions) => {
    const qs = new URLSearchParams({ workplaceId: assertUuidPathParam(workplaceId, "workplaceId") })
    if (after) qs.set("after", assertUuidPathParam(after, "after"))
    return apiFetch<EquipmentJobList>(`/equipment/jobs?${qs.toString()}`, { signal: opts?.signal })
  },

  getJob: (jobId: string, opts?: EquipmentRequestOptions) =>
    apiFetch<EquipmentJob>(`/equipment/jobs/${assertUuidPathParam(jobId, "jobId")}`, {
      signal: opts?.signal,
    }),

  cancelJob: (jobId: string, data: EquipmentCancel) =>
    apiFetch<void>(`/equipment/jobs/${assertUuidPathParam(jobId, "jobId")}/cancel`, {
      method: "POST",
      body: JSON.stringify(data),
    }),
}
