// lib/automation-helpers.ts
// Shared helpers for automation UI — single source of truth for labels, icons, statuses.

import { Bot, Webhook, Send, MessageSquare, Hash, type LucideIcon } from "lucide-react"
import type { AccountType, AccountStatus, AutomationHistoryEntry, HistoryStatus } from "@/types/automation"

// ── Account Type Metadata ────────────────────────────────────────────────

export interface AccountTypeMeta {
  label: string
  icon: LucideIcon
}

export const ACCOUNT_TYPE_META: Record<AccountType, AccountTypeMeta> = {
  telegram:   { label: "Telegram Bot", icon: Bot },
  webhook:    { label: "Webhook",      icon: Webhook },
  email:      { label: "Email SMTP",   icon: Send },
  rocketchat: { label: "Rocket.Chat",  icon: MessageSquare },
  slack:      { label: "Slack",        icon: Hash },
}

// ── Account Status Metadata ──────────────────────────────────────────────

export interface StatusMeta {
  label: string
  variant: "default" | "destructive" | "secondary" | "outline"
}

export const ACCOUNT_STATUS_MAP: Record<AccountStatus, StatusMeta> = {
  active:   { label: "Активен",   variant: "default" },
  error:    { label: "Ошибка",    variant: "destructive" },
  disabled: { label: "Отключён",  variant: "secondary" },
}

// ── History Status ───────────────────────────────────────────────────────

export const HISTORY_STATUS_MAP: Record<HistoryStatus, StatusMeta> = {
  success:         { label: "OK",       variant: "default" },
  error:           { label: "Ошибка",   variant: "destructive" },
  condition_false: { label: "Условие",  variant: "secondary" },
  skipped:         { label: "Пропуск",  variant: "outline" },
  pending:         { label: "Ожидание", variant: "outline" },
}

/** Why the entry cannot be sent again; null when it can. Same rule as HistoryEntry.CheckReplay on the server. */
export function getReplayBlockReason(entry: Pick<AutomationHistoryEntry, "channelId" | "renderedPayload">): string | null {
  if (!entry.channelId) return "Повторить можно только отправку в канал."
  if (!entry.renderedPayload) return "В записи нет текста сообщения, повторять нечего."
  return null
}

// ── Dynamic config fields per account type ───────────────────────────────

export interface ConfigField {
  key: string
  label: string
  placeholder: string
  type: "text" | "number" | "password" | "select"
  options?: { value: string; label: string }[]
  required?: boolean
}

/** Non-secret config fields shown in Account form */
export function getAccountConfigFields(accountType: AccountType): ConfigField[] {
  switch (accountType) {
    case "telegram":
      return [
        { key: "parse_mode", label: "Parse Mode", placeholder: "MarkdownV2", type: "select",
          options: [
            { value: "", label: "Не задан" },
            { value: "Markdown", label: "Markdown" },
            { value: "MarkdownV2", label: "MarkdownV2" },
            { value: "HTML", label: "HTML" },
          ] },
      ]
    case "email":
      return [
        { key: "smtp_host", label: "SMTP Host", placeholder: "smtp.gmail.com", type: "text", required: true },
        { key: "smtp_port", label: "SMTP Port", placeholder: "587", type: "text" },
        { key: "from", label: "From (email)", placeholder: "noreply@example.com", type: "text", required: true },
        { key: "content_type", label: "Content Type", placeholder: "text/plain", type: "select",
          options: [
            { value: "text/plain", label: "text/plain" },
            { value: "text/html", label: "text/html" },
          ] },
      ]
    case "webhook":
      return [
        { key: "auth_type", label: "Авторизация", placeholder: "", type: "select",
          options: [
            { value: "bearer", label: "Bearer Token" },
            { value: "header", label: "Custom Header" },
          ] },
        { key: "header_name", label: "Header Name", placeholder: "X-Webhook-Secret", type: "text" },
      ]
    case "rocketchat":
      return [
        { key: "base_url", label: "Адрес сервера", placeholder: "https://chat.example.com", type: "text", required: true },
        { key: "user_id", label: "ID пользователя", placeholder: "", type: "text", required: true },
      ]
    default:
      return []
  }
}

/** Destination fields shown in Channel form (depends on account type) */
export function getChannelDestinationFields(accountType: AccountType): ConfigField[] {
  switch (accountType) {
    case "telegram":
      return [
        { key: "chat_id", label: "Chat ID", placeholder: "-1001234567890", type: "text", required: true },
      ]
    case "email":
      return [
        { key: "to", label: "Получатели (email)", placeholder: "user@example.com, user2@example.com", type: "text", required: true },
      ]
    case "webhook":
      return [
        { key: "url", label: "Webhook URL", placeholder: "https://api.example.com/webhook", type: "text", required: true },
      ]
    case "slack":
      return [{ key: "channel_id", label: "ID канала", placeholder: "C0123", type: "text", required: true }]
    case "rocketchat":
      return [{ key: "room_id", label: "ID комнаты", placeholder: "", type: "text", required: true }]
    default:
      return []
  }
}

/** Credential label per account type */
export function getCredentialLabel(accountType: AccountType): string {
  switch (accountType) {
    case "telegram":  return "Bot Token"
    case "email":     return "SMTP Password"
    case "webhook":   return "API Key / Bearer Token"
    case "slack":     return "Bot User OAuth Token"
    case "rocketchat": return "Personal Access Token"
  }
}
