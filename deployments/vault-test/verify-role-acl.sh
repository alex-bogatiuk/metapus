#!/bin/sh
# Negative ACL check of the P001 S5 Vault roles. Renders each policy for one
# tenant, issues a token per role and expects 403 on every path the role
# must not reach and no 403 on the paths it needs. Needs VAULT_ADDR and a
# token that can write policies (a disposable dev Vault is enough: the ACL is
# checked before the request reaches a mount).
set -eu
tenant=00000000-0000-0000-0000-000000000001
here=$(cd "$(dirname "$0")" && pwd)
fail=0
for role in api worker aml-control owner-control policy-server; do
  sed "s/TENANT_ID/$tenant/g" "$here/$role-policy.hcl.template" | vault policy write "p001-$role" - >/dev/null
done
token() { vault token create -policy="p001-$1" -field=token; }
code() { # role-token method path; prints 403 or other (curl or busybox wget)
  if command -v curl >/dev/null 2>&1; then
    curl -s -o /dev/null -w '%{http_code}' -X "$2" -H "X-Vault-Token: $1" -H 'Content-Type: application/json' -d '{}' "$VAULT_ADDR/v1/$3"
  elif wget -q -O /dev/null --header "X-Vault-Token: $1" --header 'Content-Type: application/json' --post-data '{}' "$VAULT_ADDR/v1/$3" 2>&1 | grep -q ' 403 '; then
    echo 403
  else
    echo other
  fi
}
expect() { # role method path denied|allowed
  got=$(code "$(token "$1")" "$2" "$3")
  if [ "$4" = denied ] && [ "$got" != 403 ]; then echo "FAIL $1 $2 $3: $got, want 403"; fail=1; fi
  if [ "$4" = allowed ] && [ "$got" = 403 ]; then echo "FAIL $1 $2 $3: 403, want access"; fail=1; fi
}
t=tenants/$tenant
# The processing worker: signs authorizations and transactions only.
expect worker POST "transit/sign/metapus-approval-intent-$tenant" denied
expect worker POST "transit/sign/metapus-approval-risk-approval-$tenant" denied
expect worker POST "tron/$t/wallets/derive" denied
expect worker POST "tron/$t/config/policy-bundle" denied
expect worker POST "tron/$t/control/reconcile-and-unpause" denied
expect worker POST "secret/data/merchant-webhooks/x" denied
expect worker POST "transit/sign/metapus-signing-auth-$tenant" allowed
expect worker POST "tron/$t/tx/sign" allowed
# The API: approval keys and webhook secrets, never transaction signing.
expect api POST "transit/sign/metapus-signing-auth-$tenant" denied
expect api POST "tron/$t/tx/sign" denied
expect api POST "evm/$t/wallets/derive" denied
expect api POST "transit/sign/metapus-approval-intent-$tenant" allowed
# aml-control: derivation and custody, no signing.
expect aml-control POST "tron/$t/tx/sign" denied
expect aml-control POST "transit/sign/metapus-signing-auth-$tenant" denied
expect aml-control POST "tron/$t/wallets/derive" allowed
# The owner's control role: bundles and control calls only.
expect owner-control POST "tron/$t/tx/sign" denied
expect owner-control POST "transit/sign/metapus-approval-intent-$tenant" denied
expect owner-control POST "auth/approle/role/metapus-worker/secret-id" denied
expect owner-control POST "sys/policies/acl/x" denied
expect owner-control POST "tron/$t/control/override" allowed
# The policy server: its own approval keys, inventory and pause only.
expect policy-server POST "tron/$t/tx/sign" denied
expect policy-server POST "transit/sign/metapus-approval-intent-$tenant" denied
expect policy-server POST "transit/sign/metapus-signing-auth-$tenant" denied
expect policy-server POST "tron/$t/control/reconcile-and-unpause" denied
expect policy-server POST "tron/$t/config/policy-bundle" denied
expect policy-server POST "evm/$t/wallets/derive" denied
expect policy-server POST "transit/sign/metapus-approval-risk-approval-ps-$tenant" allowed
expect policy-server POST "tron/$t/control/pause" allowed
expect policy-server POST "evm/$t/control/pause" allowed
# Another tenant is out of reach for every role.
expect policy-server POST "tron/tenants/00000000-0000-0000-0000-000000000002/control/pause" denied
expect worker POST "tron/tenants/00000000-0000-0000-0000-000000000002/tx/sign" denied
[ "$fail" = 0 ] && echo "all role ACL checks passed"
exit "$fail"
