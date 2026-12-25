/**
 * The crypto-processing configuration's display vocabulary for platform
 * screens: status colours, permission resource labels and worker jobs.
 */
import { registerResourceLabels } from "@/lib/security-registry"
import { registerStatusColors } from "@/lib/status-colors"
import { registerWorkerJobs } from "@/types/worker-job"

export function registerCryptoLabels(): void {
  registerStatusColors({
    // Crypto invoice
    "Ожидает оплаты": "warning",
    "Частично оплачен": "info",
    "Оплачен": "success",
    "Переплата": "warning",
    "Истёк": "danger",
    "Завершён": "success",
    "Недоплата": "warning",
    "Отозван": "danger",
    // Crypto payment
    "Обнаружен": "warning",
    "Подтверждается": "info",
    "Подписан": "info",
    "Отправлен": "warning",
    "Reorged": "danger",
    "Рассчитан": "success",
    "Реорганизация": "danger",
    // Withdrawals, sweeps and requests
    "Ожидает подписи": "warning",
    "Ожидает утверждения": "warning",
    "Утверждён": "info",
    "Утверждена": "info",
    "Подписывается": "info",
    "Отправлена": "warning",
    "Подтверждена": "success",
    "Требует сверки": "danger",
    "Частичная ошибка": "warning",
    "Отклонена": "danger",
    // Network operation and resource rental
    "Выполнена": "success",
    "Отменена сетью": "danger",
    "Заказывается": "warning",
    "Делегирована": "info",
    "Активна": "success",
    "Возвращается": "info",
    "Удержана": "danger",
    // Wallet
    "Свободен": "success",
    "Занят": "warning",
    "Ожидает свипа": "info",
  })

  registerResourceLabels({
    register_crypto_merchant_balance: "Регистр остатков мерчантов",
    register_crypto_balance: "Регистр балансов кошельков",
    report_document_journal: "Журнал документов",
    report_crypto_turnover: "Отчёт по криптообороту",
    crypto_network: "Криптосети",
    crypto_receipt: "Невыясненные поступления",
    crypto_reconciliation: "Криптосверка",
    crypto_custody_adjustment: "Корректировки хранения",
  })

  registerWorkerJobs({
    categories: [{ value: "crypto", label: "Криптовалюта" }],
    names: [
      { value: "crypto.expiration", label: "Крипто: истечение инвойсов" },
      { value: "crypto.sweep_eval", label: "Крипто: оценка свипа" },
    ],
  })
}
