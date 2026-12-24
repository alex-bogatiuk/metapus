import { defaultFilter } from "cmdk"

/** cmdk value prefix of the records the server found: it has matched them already. */
export const COMMAND_RECORD_PREFIX = "record:"

/** A match whose words stand in another order than typed. */
const _reorderedScore = 0.01

const normalize = (text: string) => text.toLowerCase().replaceAll("ё", "е")

/**
 * Scores a palette row against the typed text. Every typed word must occur in the
 * row's title or keywords: cmdk alone also accepts letters scattered over the text,
 * so a counterparty's name used to end in an unrelated page.
 *
 * A row's value starts with its technical id ("nav:items Номенклатура"), which is not searched.
 */
export function commandFilter(value: string, search: string, keywords: string[] = []): number {
  if (value.startsWith(COMMAND_RECORD_PREFIX)) return 1
  const text = normalize([value.slice(value.indexOf(" ") + 1), ...keywords].join(" "))
  const query = normalize(search.trim())
  if (!query.split(/\s+/).every((word) => text.includes(word))) return 0
  return Math.max(defaultFilter(text, query), _reorderedScore)
}
