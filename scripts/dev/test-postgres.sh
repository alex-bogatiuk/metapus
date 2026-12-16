#!/usr/bin/env bash
# Recreates the disposable PostgreSQL cluster for integration tests.
#
# Its data lives in tmpfs with durability off: the suite creates hundreds of
# databases per run and none of them is worth a write to disk. Recreating the
# container drops every database in it, and so does a Docker restart.
#
#   make test-db                      # or: bash scripts/dev/test-postgres.sh
#   make test-integration
#
# Settings: METAPUS_TEST_PG_NAME (metapus-it-pg), METAPUS_TEST_PG_PORT (55432),
# METAPUS_TEST_PG_TMPFS (4g). FORCE=1 recreates it even while clients are
# connected, which aborts their test runs.
set -euo pipefail

name=${METAPUS_TEST_PG_NAME:-metapus-it-pg}
port=${METAPUS_TEST_PG_PORT:-55432}
size=${METAPUS_TEST_PG_TMPFS:-4g}

if [ -n "$(docker ps -q --filter "name=^${name}$")" ] && [ "${FORCE:-}" != 1 ]; then
	clients=$(docker exec "$name" psql -U postgres -Atqc \
		"SELECT count(*) FROM pg_stat_activity WHERE backend_type = 'client backend' AND pid <> pg_backend_pid()" || echo 0)
	if [ "$clients" != 0 ]; then
		echo "$name has $clients client connection(s): a test run may be in progress." >&2
		echo "Wait for it to finish, or rerun with FORCE=1 to abort it." >&2
		exit 1
	fi
fi

docker rm -f -v "$name" >/dev/null 2>&1 || true
# --shm-size: the full gate outgrows Docker's 64 MB /dev/shm.
docker run -d --name "$name" \
	--shm-size=1g \
	--tmpfs "/var/lib/postgresql/data:rw,size=${size}" \
	-e POSTGRES_PASSWORD=postgres \
	-p "${port}:5432" \
	postgres:17-alpine \
	-c fsync=off -c synchronous_commit=off -c full_page_writes=off >/dev/null

for _ in $(seq 60); do
	if docker exec "$name" pg_isready -U postgres -q 2>/dev/null; then
		echo "Test cluster $name is ready:"
		echo "  export METAPUS_TEST_ADMIN_DSN='postgres://postgres:postgres@localhost:${port}/postgres?sslmode=disable'"
		exit 0
	fi
	sleep 1
done
echo "$name did not become ready; see: docker logs $name" >&2
exit 1
