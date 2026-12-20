import type * as Wire from "@/types/generated/http-contracts"
/**
 * Notification types — mirrors backend domain/notifications model.
 */

/** Notification severity level — drives icon and color in the UI. */
export type NotifSeverity = "info" | "warning" | "error" | "success"

/** A single in-app notification. */
export type NotificationResponse = Wire.NotificationResponse & { severity: NotifSeverity }

/** Response envelope for the notification list endpoint. */
export type NotificationListResponse = Omit<Wire.NotificationListResponse, "items"> & { items: NotificationResponse[] }
