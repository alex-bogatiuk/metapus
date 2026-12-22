import { format, parse, isValid } from "date-fns"

/** Apply a date mask dynamically based on user format */
function applyDateMask(raw: string, dateFormat: string): string {
  const digits = raw.replace(/\D/g, "").slice(0, 8)
  let result = ""
  
  if (dateFormat === "yyyy-MM-dd") {
    // mask: ####-##-##
    for (let i = 0; i < digits.length; i++) {
      if (i === 4 || i === 6) result += "-"
      result += digits[i]
    }
  } else if (dateFormat === "MM/dd/yyyy") {
    // mask: ##/##/####
    for (let i = 0; i < digits.length; i++) {
      if (i === 2 || i === 4) result += "/"
      result += digits[i]
    }
  } else {
    // mask: ##.##.####
    for (let i = 0; i < digits.length; i++) {
      if (i === 2 || i === 4) result += "."
      result += digits[i]
    }
  }
  return result
}

/** The mask shown for a date being typed: dd.MM.yyyy reads "дд.мм.гггг". */
export function dateMask(dateFormat: string): string {
  return dateFormat.replace(/d/g, "д").replace(/M/g, "м").replace(/y/g, "г")
}

/**
 * Puts what an edit left in the field back under the mask and says where the
 * caret goes: after the same digit as before. A digit typed into a full date
 * replaces the next one instead of being lost.
 */
export function editDateText(raw: string, caret: number, dateFormat: string): { text: string; caret: number } {
  const before = raw.slice(0, caret).replace(/\D/g, "")
  const after = raw.slice(caret).replace(/\D/g, "")
  const excess = Math.max(0, before.length + after.length - 8)
  const text = applyDateMask(before + after.slice(excess), dateFormat)

  let position = 0
  for (let left = Math.min(before.length, 8); left > 0; position++) {
    if (/\d/.test(text[position])) left--
  }
  return { text, caret: position }
}

/** Try to parse a string into a valid Date */
export function tryParse(text: string, dateFormat: string): Date | undefined {
  if (text.length !== 10) return undefined
  const d = parse(text, dateFormat, new Date())
  return isValid(d) ? d : undefined
}

/** Format a Date to the user's format, or return empty string */
export function fmtDateStr(date: Date | undefined | null, dateFormat: string): string {
  if (!date) return ""
  return format(date, dateFormat)
}

/** 
 * Smart parsing for date entry.
 * Adapts to the user's date format left-to-right.
 */
export function parseSmartDate(raw: string, dateFormat: string): string | null {
  const digits = raw.replace(/\D/g, "")
  if (!digits) return null

  const now = new Date()
  let d = format(now, "dd")
  let m = format(now, "MM")
  let y = format(now, "yyyy")

  const isYMD = dateFormat === "yyyy-MM-dd"
  const isMDY = dateFormat === "MM/dd/yyyy"

  if (isYMD) {
    if (digits.length <= 2) {
      y = `20${digits}`
    } else if (digits.length <= 4) {
      y = digits.padEnd(4, "0")
    } else if (digits.length <= 6) {
      if (digits.startsWith("20")) {
        y = digits.slice(0, 4)
        m = digits.slice(4, 6).padStart(2, "0")
      } else {
        y = `20${digits.slice(0, 2)}`
        m = digits.slice(2, 4).padStart(2, "0")
        d = digits.slice(4, 6).padStart(2, "0")
      }
    } else {
      y = digits.slice(0, 4)
      m = digits.slice(4, 6).padStart(2, "0")
      d = digits.slice(6, 8).padStart(2, "0")
    }
  } else {
    const first = digits.slice(0, 2).padStart(2, "0")
    const second = digits.length > 2 ? digits.slice(2, 4).padStart(2, "0") : (isMDY ? d : m)
    const thirdStr = digits.slice(4, 8)
    const third = thirdStr ? (thirdStr.length === 2 ? `20${thirdStr}` : thirdStr.padEnd(4, "0")) : y

    if (isMDY) {
      m = first
      if (digits.length > 2) d = second
      if (digits.length > 4) y = third
    } else {
      d = first
      if (digits.length > 2) m = second
      if (digits.length > 4) y = third
    }
  }

  let formatted = ""
  if (isYMD) formatted = `${y}-${m}-${d}`
  else if (isMDY) formatted = `${m}/${d}/${y}`
  else formatted = `${d}.${m}.${y}`

  const parsedDate = parse(formatted, dateFormat, new Date())
  if (!isValid(parsedDate)) return null
  
  if (format(parsedDate, "dd") !== d || format(parsedDate, "MM") !== m || format(parsedDate, "yyyy") !== y) {
      return null
  }

  return formatted
}
