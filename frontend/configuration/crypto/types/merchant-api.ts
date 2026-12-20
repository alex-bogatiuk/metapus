/** API key scope identifiers — must match Go merchant.APIKeyScope constants */
export type APIKeyScope =
  | 'invoice:create'
  | 'invoice:read'
  | 'address:create'
  | 'webhook:endpoint:read'
  | 'webhook:endpoint:write'
  | 'webhook:event:read'
  | 'webhook:event:redeliver'

export const API_KEY_SCOPES: { value: APIKeyScope; label: string }[] = [
  { value: 'invoice:create', label: 'Создание инвойсов' },
  { value: 'invoice:read', label: 'Чтение инвойсов' },
  { value: 'address:create', label: 'Создание кошельков' },
  { value: 'webhook:endpoint:read', label: 'Чтение webhook endpoints' },
  { value: 'webhook:endpoint:write', label: 'Управление webhook endpoints' },
  { value: 'webhook:event:read', label: 'Чтение webhook events' },
  { value: 'webhook:event:redeliver', label: 'Повторная доставка webhook events' },
]

/**
 * MerchantRole values — must match Go domain/catalogs/merchant.MerchantRole iota+1.
 * When adding a new role: add const here + label in MERCHANT_ROLES.
 */
export const MerchantRole = {
  Owner: 1,
  Manager: 2,
  Viewer: 3,
} as const
export type MerchantRole = typeof MerchantRole[keyof typeof MerchantRole]

export const MERCHANT_ROLES: { value: MerchantRole; label: string; description: string }[] = [
  { value: MerchantRole.Owner, label: 'Владелец', description: 'Полный доступ, управление ключами и пользователями' },
  { value: MerchantRole.Manager, label: 'Менеджер', description: 'Просмотр документов и операций, без настроек' },
  { value: MerchantRole.Viewer, label: 'Наблюдатель', description: 'Только чтение платёжных документов' },
]
