import useSWR from "swr"
import { api } from "@/lib/api"

/** The tenant's IANA timezone for an administrator's screen, undefined until it is read. */
export function useTenantTimezone(): string | undefined {
  return useSWR("tenant-timezone", async () => (await api.settings.get()).general.timezone).data
}
