/**
 * Table-cell field navigation utility.
 *
 * Advances focus/activation to the next editable field within a table row.
 * Used by:
 *  - ReferenceField (autoAdvance after selection)
 *  - DocumentLineRow (Tab from plain input to next combobox)
 *
 * Rules:
 *  - Combobox (`[role=combobox]`) → `.click()` to open its dropdown
 *  - Plain input → `.focus()`
 *  - Skips cells with no editable field (e.g. read-only amount columns)
 */

/**
 * Advance from the current element's `<td>` to the next editable field
 * in subsequent `<td>` siblings.
 *
 * @returns `true` if a next field was found and activated.
 */
export function advanceToNextField(fromElement: HTMLElement): boolean {
  const td = fromElement.closest("td")
  if (!td) return false

  let nextTd = td.nextElementSibling as HTMLElement | null
  while (nextTd) {
    const combobox = nextTd.querySelector<HTMLElement>("[role=combobox]")
    if (combobox) {
      combobox.click()
      return true
    }
    const input = nextTd.querySelector<HTMLInputElement>("input:not([type=hidden])")
    if (input) {
      input.focus()
      return true
    }
    nextTd = nextTd.nextElementSibling as HTMLElement | null
  }
  return false
}
