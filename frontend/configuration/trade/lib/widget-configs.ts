import { z } from "zod"

export const tradeOrdersConfigSchema = z.object({
  scope: z.enum(["active", "all"]),
})
export type TradeOrdersConfig = z.infer<typeof tradeOrdersConfigSchema>

export const tradeRecentOrdersConfigSchema = z.object({
  limit: z.int().min(1).max(20),
})
export type TradeRecentOrdersConfig = z.infer<typeof tradeRecentOrdersConfigSchema>

export const TRADE_ORDER_SCOPE_LABELS: Record<TradeOrdersConfig["scope"], string> = {
  active: "Открытые и в работе",
  all: "Все заказы",
}
