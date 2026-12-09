#!/bin/sh
# Applies the crypto worker's database roles (P001 S5, I1) after the
# migrations: metapus_worker (processing and the wallet pool) and
# metapus_approval_signer (the approval signer). Creates each role or resets
# its password, then grants the meta database and every live tenant
# database. Idempotent; run it after every migration. Needs psql, PGHOST,
# PGUSER, PGPASSWORD (the table owner), META_DB, WORKER_DB_PASSWORD and
# APPROVAL_SIGNER_DB_PASSWORD.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
: "${META_DB:?}" "${WORKER_DB_PASSWORD:?}" "${APPROVAL_SIGNER_DB_PASSWORD:?}"

login_role() { # name password
  psql -v ON_ERROR_STOP=1 -q -d "$META_DB" -v role="$1" -v pw="$2" <<'SQL'
SELECT format('CREATE ROLE %I LOGIN PASSWORD %L', :'role', :'pw')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'role') \gexec
SELECT format('ALTER ROLE %I LOGIN PASSWORD %L', :'role', :'pw') \gexec
SQL
}
login_role metapus_worker "$WORKER_DB_PASSWORD"
login_role metapus_approval_signer "$APPROVAL_SIGNER_DB_PASSWORD"

psql -v ON_ERROR_STOP=1 -q -d "$META_DB" -f "$here/worker-role-meta.sql"
psql -v ON_ERROR_STOP=1 -q -d "$META_DB" -f "$here/approval-signer-role-meta.sql"
for db in $(psql -v ON_ERROR_STOP=1 -tA -d "$META_DB" -c "SELECT db_name FROM tenants WHERE status IN ('active', 'suspended') ORDER BY db_name"); do
  psql -v ON_ERROR_STOP=1 -q -d "$db" -f "$here/worker-role-tenant.sql"
  psql -v ON_ERROR_STOP=1 -q -d "$db" -f "$here/approval-signer-role-tenant.sql"
  echo "worker roles applied to $db"
done
echo "worker roles applied to $META_DB"
