#!/bin/sh
# Configures Vault for D_audit (P001 S4, I9). Run by the Vault operator.
#
# Two audit devices: d-audit ships to the WORM store of the owner's audit
# account, d-ps to the policy server's account. Vault refuses every request
# when no audit device can record it, so signing stops when both are down.
# The tx/sign response fields below are written unhashed, so the D_audit
# alerter can count signed withdrawals without trusting the policy server.
set -eu
: "${D_AUDIT_FILE:=/vault/audit/d-audit.log}"
: "${D_PS_SOCKET:=ps-audit.internal:9090}"
keys=tx_id,authorization_id,intent_digest,basis_type,basis_id,purpose,amount_minor_units,usd_cents,network,contract_address,destination_address,reused,generation

vault audit enable -path=d-audit file file_path="$D_AUDIT_FILE" mode=0600
vault audit enable -path=d-ps socket address="$D_PS_SOCKET" socket_type=tcp
for mount in tron evm; do
  vault secrets tune -audit-non-hmac-response-keys="$keys" "$mount/"
done
vault audit list -detailed
