import { z } from "zod"
import type { JsonValue } from "@/lib/json-value"

const objectsSchema = z.array(z.object({ name: z.string().min(1), url: z.string().optional() }))

export interface MessagePart {
    text: string
    /** The page of the object the text names. */
    href?: string
}

/** Another site must not get into a message of ours: only addresses inside the application are links. */
const isOwnPage = (url: string | undefined): url is string => !!url && /^\/(?![/\\])/.test(url)

/**
 * Cuts a server message at the names of the objects it is about
 * (`details.objects`), so that each of them can be shown as a link.
 */
export function linkedMessage(message: string, objects: JsonValue | undefined): MessagePart[] {
    const parsed = objectsSchema.safeParse(objects)
    // The longest name first: "ПКО-1" stands inside "ПКО-10".
    const links = (parsed.success ? parsed.data : []).filter((object) => isOwnPage(object.url))
        .sort((a, b) => b.name.length - a.name.length)
    const parts: MessagePart[] = []
    const used = new Set<object>()
    let text = ""
    for (let at = 0; at < message.length;) {
        const starts = links.filter((link) => message.startsWith(link.name, at))
        // Two documents of one number stand in the message in the server's order.
        const link = starts.find((candidate) => !used.has(candidate) && candidate.name === starts[0].name) ?? starts[0]
        if (!link) {
            text += message[at++]
            continue
        }
        used.add(link)
        if (text) parts.push({ text })
        text = ""
        parts.push({ text: link.name, href: link.url })
        at += link.name.length
    }
    if (text) parts.push({ text })
    return parts
}
