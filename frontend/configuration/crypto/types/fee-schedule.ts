/** Fee direction — must match backend FeeDirection values. */
type FeeDirection = "processing" | "withdrawal" | "payout" | "settlement" | "refund"

export const FEE_DIRECTIONS: { value: FeeDirection; label: string; description: string }[] = [
  { value: "processing", label: "Приём", description: "Комиссия с входящих платежей клиентов" },
  { value: "withdrawal", label: "Вывод", description: "Комиссия за вывод средств мерчантом" },
  { value: "payout", label: "Выплата", description: "Комиссия за выплаты клиентам мерчанта" },
  { value: "settlement", label: "Расчёт", description: "Комиссия за взаиморасчёт" },
  { value: "refund", label: "Возврат", description: "Комиссия за возврат средств" },
]

export function formatBasisPoints(bp: number): string {
  return `${bp / 100}%`
}
