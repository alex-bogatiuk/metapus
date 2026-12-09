#!/bin/sh
# Applies the processing worker's database role (P001 S5, I1) after the
# migrations: creates metapus_worker or resets its password, then grants
# the meta database and every live tenant database. Idempotent; run it
# after every migration. Needs psql, PGHOST, PGUSER, PGPASSWORD (the table
# owner), META_DB and WORKER_DB_PASSWORD.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
: "${META_DB:?}" "${WORKER_DB_PASSWORD:?}"
psql -v ON_ERROR_STOP=1 -q -d "$META_DB" -v pw="$WORKER_DB_PASSWORD" <<'SQL'
SELECT format('CREATE ROLE metapus_worker LOGIN PASSWORD %L', :'pw')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'metapus_worker') \gexec
SELECT format('ALTER ROLE metapus_worker LOGIN PASSWORD %L', :'pw') \gexec
SQL
psql -v ON_ERROR_STOP=1 -q -d "$META_DB" -f "$here/worker-role-meta.sql"
for db in $(psql -v ON_ERROR_STOP=1 -tA -d "$META_DB" -c "SELECT db_name FROM tenants WHERE status IN ('active', 'suspended') ORDER BY db_name"); do
  psql -v ON_ERROR_STOP=1 -q -d "$db" -f "$here/worker-role-tenant.sql"
  echo "worker role applied to $db"
done
echo "worker role applied to $META_DB"
