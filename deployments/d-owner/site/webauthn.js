// Shared code of the D_owner pages (P001 S4). No dependencies, no network
// calls: the pages only talk to the phone's passkey and show JSON that a
// person copies.

export function b64url(bytes) {
  let binary = "";
  for (const byte of new Uint8Array(bytes)) binary += String.fromCharCode(byte);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function fromB64url(text) {
  const padded = text.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((text.length + 3) % 4);
  return Uint8Array.from(atob(padded), (c) => c.charCodeAt(0));
}

// canonicalJSON matches the plugin's digestParams: object keys sorted, no
// whitespace, no HTML escaping.
export function canonicalJSON(value) {
  if (Array.isArray(value)) return "[" + value.map(canonicalJSON).join(",") + "]";
  if (value !== null && typeof value === "object") {
    return "{" + Object.keys(value).sort().map((key) => JSON.stringify(key) + ":" + canonicalJSON(value[key])).join(",") + "}";
  }
  return JSON.stringify(value);
}

async function sha256(text) {
  return new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text)));
}

export async function hex(bytes) {
  return [...bytes].map((b) => b.toString(16).padStart(2, "0")).join("");
}

// controlChallenge is tron.ControlChallenge: SHA-256 over
// metapus-control-v1|plugin|tenant|epoch|nonce|action|params_digest|issued_at|expires_at.
export async function controlChallenge(draft) {
  const paramsDigest = await hex(await sha256(canonicalJSON(draft.params ?? {})));
  const parts = ["metapus-control-v1", draft.plugin, draft.tenant_id, String(draft.epoch), draft.nonce, draft.action,
    paramsDigest, draft.issued_at, draft.expires_at];
  return sha256(parts.join("|"));
}

export function rfc3339(date) {
  return date.toISOString().replace(/\.\d{3}Z$/, "Z");
}
