/**
 * Whether the user's permission codes grant `code`. A "*" segment of `code`
 * stands for any one segment, so "register:*:import" is held by whoever may
 * load some register: a screen for several objects opens for any of them.
 */
export function holdsPermission(codes: readonly string[] | undefined, code: string): boolean {
  if (!codes) return false
  if (!code.includes("*")) return codes.includes(code)
  const pattern = code.split(":")
  return codes.some((held) => {
    const parts = held.split(":")
    return parts.length === pattern.length && pattern.every((part, i) => part === "*" || part === parts[i])
  })
}
