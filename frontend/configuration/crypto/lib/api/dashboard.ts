import "./contracts" // registers the configuration's route contracts before any request
import { checkedJSON } from "@/lib/api/core"
import { AdminDashboardQueuesResponseSchema, AdminDashboardFinanceResponseSchema, AdminDashboardAnalyticsResponseSchema } from "@/configuration/crypto/lib/generated/http-contract-schemas"

export const dashboardApi = {
  queues: (kind = "all", limit = 5) => checkedJSON(`/admin/dashboard/queues?${new URLSearchParams({ kind, limit: String(limit) })}`, AdminDashboardQueuesResponseSchema),
  finance: () => checkedJSON("/admin/dashboard/finance", AdminDashboardFinanceResponseSchema),
  analytics: (period = "30d") => checkedJSON(`/admin/dashboard/analytics?period=${encodeURIComponent(period)}`, AdminDashboardAnalyticsResponseSchema),
}
