// Control-call signing page of D_owner (P001 S4).
import { b64url, controlChallenge, rfc3339 } from "./webauthn.js";
const rpID = document.querySelector('meta[name="metapus-rp-id"]').content;
const actions = { "reconcile-and-unpause": "Сверка и снятие остановки", "override": "Ужесточение политики",
  "cancel-pending-policy": "Отмена ожидающего бандла", "switch-ps-standby": "Переключение на резервные ключи PS" };
let draft;
const error = document.getElementById("error");
document.getElementById("review").addEventListener("click", () => {
  error.textContent = "";
  try {
    draft = JSON.parse(document.getElementById("draft").value);
    if (!actions[draft.action] || !["tron", "evm"].includes(draft.plugin) || !draft.tenant_id || !draft.nonce) throw new Error("неполный черновик");
    if (!draft.issued_at) {
      const now = new Date();
      draft.issued_at = rfc3339(now);
      draft.expires_at = rfc3339(new Date(now.getTime() + 10 * 60 * 1000));
      draft.assertions = [];
    }
    document.getElementById("action").textContent = actions[draft.action];
    document.getElementById("plugin").textContent = draft.plugin;
    document.getElementById("tenant").textContent = draft.tenant_id;
    document.getElementById("params").textContent = JSON.stringify(draft.params ?? {}, null, 2);
    document.getElementById("expires").textContent = draft.expires_at;
    document.getElementById("summary").hidden = false;
  } catch (e) {
    error.textContent = "Черновик не разобран: " + e.message;
  }
});
document.getElementById("sign").addEventListener("click", async () => {
  error.textContent = "";
  try {
    const challenge = await controlChallenge(draft);
    const assertion = await navigator.credentials.get({ publicKey: { challenge, rpId: rpID, userVerification: "required" } });
    draft.assertions = [...(draft.assertions ?? []), {
      credential_id: b64url(assertion.rawId), authenticator_data: b64url(assertion.response.authenticatorData),
      client_data_json: b64url(assertion.response.clientDataJSON), signature: b64url(assertion.response.signature),
    }];
    document.getElementById("output").textContent = JSON.stringify(draft, null, 2);
    document.getElementById("result").hidden = false;
  } catch (e) {
    error.textContent = "Подпись не получена: " + e.message;
  }
});
