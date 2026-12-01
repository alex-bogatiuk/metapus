// node --test deployments/d-owner/site/webauthn.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { canonicalJSON, controlChallenge, hex } from "./webauthn.js";
import { createHash } from "node:crypto";

test("canonical JSON matches the plugin vector", () => {
  const text = canonicalJSON({ b: 1, a: "x<y&z", n: { d: [2, 1], c: null } });
  assert.equal(createHash("sha256").update(text).digest("hex"), "1545dbb89f5844f61135079b7e12a7a359161168118916551eb36fa816ed10c4");
});

test("challenge matches the plugin vector", async () => {
  const challenge = await controlChallenge({ plugin: "tron", tenant_id: "00000000-0000-0000-0000-000000000001", epoch: 3,
    nonce: "00112233445566778899aabbccddeeff", action: "reconcile-and-unpause", params: {},
    issued_at: "2026-12-01T12:00:00Z", expires_at: "2026-12-01T12:10:00Z" });
  assert.equal(await hex(challenge), "2522a042c279e3c53878411a12ccfa97af57b5b808610d8979ec525756fa2fb2");
});
