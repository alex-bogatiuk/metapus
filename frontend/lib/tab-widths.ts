/** The widest tab, px: a long name of a list is read whole while the close button is hidden. */
export const TAB_WIDEST = 236
/** The narrowest shortened tab, px: the number of a document is read whole. */
export const TAB_NARROWEST = 152
/** The same on a phone, where a wider tab would fill the strip alone. */
export const TAB_NARROWEST_PHONE = 120

const sum = (values: readonly number[]) => values.reduce((total, value) => total + value, 0)

/** The even share of the room for those that take it, when the others keep their own width. */
function evenShare(needs: readonly number[], room: number, keepsOwn: (need: number, share: number) => boolean) {
  let sharing = needs
  for (;;) {
    const share = room / sharing.length
    const own = sharing.filter((need) => keepsOwn(need, share))
    if (own.length === 0 || own.length === sharing.length) return share
    room -= sum(own)
    sharing = sharing.filter((need) => !keepsOwn(need, share))
  }
}

/**
 * Widths of tabs in a strip, given what each title needs. While there is room
 * the tabs are equal. As it runs out the short ones give up their empty space
 * little by little, and only when none is left the longest are shortened. Below
 * the narrowest width nothing is shortened: the strip scrolls. Every step goes
 * on from the one before, so one more tab never rearranges the whole strip.
 */
export function tabWidths(needs: readonly number[], room: number, narrowest: number): number[] {
  const wanted = needs.map((need) => Math.min(need, TAB_WIDEST))
  if (sum(wanted) <= room) {
    const share = evenShare(wanted, room, (need, even) => need > even)
    return wanted.map((need) => Math.floor(Math.max(need, Math.min(share, TAB_WIDEST))))
  }
  const share = evenShare(wanted, room, (need, even) => need < even)
  return wanted.map((need) => Math.floor(Math.min(need, Math.max(share, narrowest))))
}
