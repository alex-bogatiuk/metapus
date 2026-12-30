export function isMatrix(value: string) {
  return value.includes("\x1d") || /^01\d{14}21/.test(value) && value.length >= 31
}

export function validMatrix(value: string) {
  if (!/^01\d{14}21[!-~]{13}\x1d(?:91[!-~]{4}\x1d92[!-~]{44}|93[!-~]{4})$/.test(value)) return false
  const digits = value.slice(2, 16)
  return digits !== "00000000000000" && [...digits].reduce((sum, d, i) => sum + Number(d) * (i % 2 ? 1 : 3), 0) % 10 === 0
}

export function matrixColumn(code: string) {
  return isMatrix(code) ? { field: "markingCodes", identity: (value: string) => value.slice(0, 31), valid: validMatrix } : null
}

// Protocol quantities have four fractional digits. Parse the entered digits
// directly, without rounding an intermediate floating point volume.
export function scaledQuantity(raw: string) {
  const match = /^(\d{1,12})(?:[,.](\d{1,4}))?$/.exec(raw.trim())
  if (!match) return null
  const integer = Number(match[1] + (match[2] ?? "").padEnd(4, "0"))
  return integer > 0 && Number.isSafeInteger(integer) ? integer : null
}
