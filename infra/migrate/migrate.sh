#!/bin/sh
# One-shot job: applies the SQL migrations of every service database, as the <svc>_owner role.
# The running services connect as <svc>_app (DML only) and never change the schema.
# MIGRATE_TARGETS lists the databases; each needs PG_<SVC>_OWNER_PASSWORD and /migrations/<svc>.
set -eu

: "${MIGRATE_TARGETS:?}"
: "${PGHOST:=postgres}"
: "${PGPORT:=5432}"
: "${PGSSLMODE:=disable}"

for svc in $MIGRATE_TARGETS; do
  var="PG_$(echo "$svc" | tr 'a-z' 'A-Z')_OWNER_PASSWORD"
  eval "pw=\${$var:?missing $var}"
  echo "migrate: ${svc}"
  DATABASE_URL="postgres://${svc}_owner:${pw}@${PGHOST}:${PGPORT}/${svc}?sslmode=${PGSSLMODE}" \
    dbmate --no-dump-schema --wait --wait-timeout 60s \
           --migrations-dir "/migrations/${svc}" --migrations-table schema_migrations up
done
echo "migrate: done"
