// Passkey registration page of D_owner (P001 S4).
import { b64url } from "./webauthn.js";
const rpID = document.querySelector('meta[name="metapus-rp-id"]').content;
document.getElementById("create").addEventListener("click", async () => {
  const error = document.getElementById("error");
  error.textContent = "";
  const approver = document.getElementById("approver").value.trim();
  const device = document.getElementById("device").value.trim() || "phone";
  if (!/^[a-z0-9_-]{1,40}$/.test(approver)) { error.textContent = "Идентификатор: латиница, цифры, - и _"; return; }
  try {
    const credential = await navigator.credentials.create({ publicKey: {
      rp: { id: rpID, name: "Metapus security" },
      user: { id: crypto.getRandomValues(new Uint8Array(16)), name: approver + " · " + device, displayName: approver + " · " + device },
      challenge: crypto.getRandomValues(new Uint8Array(32)),
      pubKeyCredParams: [{ type: "public-key", alg: -7 }],
      authenticatorSelection: { userVerification: "required", residentKey: "required" },
      attestation: "none",
    } });
    const publicKey = credential.response.getPublicKey();
    if (!publicKey || credential.response.getPublicKeyAlgorithm() !== -7) throw new Error("телефон не выдал ключ P-256");
    document.getElementById("output").textContent = JSON.stringify({
      approver_id: approver, device, credential_id: b64url(credential.rawId), public_key: b64url(publicKey), rp_id: rpID,
    }, null, 2);
    document.getElementById("result").hidden = false;
  } catch (e) {
    error.textContent = "Не удалось создать passkey: " + e.message;
  }
});
