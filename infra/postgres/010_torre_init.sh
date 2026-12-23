#!/bin/bash
# Runs once, on an empty data volume, after the image's own TimescaleDB scripts.
# Creates one database and two roles per service (docs/decisoes/0003):
#   <svc>_owner  owns the schema; used only by migrations
#   <svc>_app    used by the running service; DML only
# TimescaleDB stays ONLY in the telemetry database.
set -euo pipefail

psql_su() { psql -v ON_ERROR_STOP=1 --no-psqlrc --username "$POSTGRES_USER" "$@"; }

# The upstream script that installed TimescaleDB in template1/postgres is removed in infra/postgres/Dockerfile.
psql_su -d postgres -c 'REVOKE CONNECT ON DATABASE postgres FROM PUBLIC;'
psql_su -d postgres -c 'REVOKE CONNECT ON DATABASE template1 FROM PUBLIC;'

# create_service <svc> <owner_password> <app_password> <app_table_privileges>
create_service() {
  local svc="$1" owner_pw="$2" app_pw="$3" privs="$4"
  echo "torre-init: database ${svc} (app privileges: ${privs})"
  psql_su -d postgres \
    -v svc="$svc" -v owner_pw="$owner_pw" -v app_pw="$app_pw" <<'SQL'
SELECT format('CREATE ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD %L', :'svc' || '_owner', :'owner_pw') \gexec
SELECT format('CREATE ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE CONNECTION LIMIT 20 PASSWORD %L', :'svc' || '_app', :'app_pw') \gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'svc', :'svc' || '_owner') \gexec
SELECT format('REVOKE ALL ON DATABASE %I FROM PUBLIC', :'svc') \gexec
SELECT format('GRANT CONNECT, TEMPORARY ON DATABASE %I TO %I', :'svc', :'svc' || '_app') \gexec
SQL
  psql_su -d "$svc" -v svc="$svc" -v privs="$privs" <<'SQL'
REVOKE ALL ON SCHEMA public FROM PUBLIC;
SELECT format('GRANT USAGE ON SCHEMA public TO %I', :'svc' || '_app') \gexec
SELECT format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT %s ON TABLES TO %I',
              :'svc' || '_owner', :'privs', :'svc' || '_app') \gexec
SELECT format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO %I',
              :'svc' || '_owner', :'svc' || '_app') \gexec
SQL
}

create_service inventory "$PG_INVENTORY_OWNER_PASSWORD" "$PG_INVENTORY_APP_PASSWORD" "SELECT, INSERT, UPDATE, DELETE"
create_service orders    "$PG_ORDERS_OWNER_PASSWORD"    "$PG_ORDERS_APP_PASSWORD"    "SELECT, INSERT, UPDATE, DELETE"
create_service telemetry "$PG_TELEMETRY_OWNER_PASSWORD" "$PG_TELEMETRY_APP_PASSWORD" "SELECT, INSERT, UPDATE, DELETE"
# Audit trail: the service role can only insert and read, enforced by the database.
create_service audit     "$PG_AUDIT_OWNER_PASSWORD"     "$PG_AUDIT_APP_PASSWORD"     "SELECT, INSERT"

echo "torre-init: TimescaleDB (Apache 2 edition) only in the telemetry database"
psql_su -d telemetry -c 'CREATE EXTENSION IF NOT EXISTS timescaledb;'

echo "torre-init: keycloak database"
psql_su -d postgres -v pw="$PG_KEYCLOAK_PASSWORD" <<'SQL'
SELECT format('CREATE ROLE keycloak LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD %L', :'pw') \gexec
CREATE DATABASE keycloak OWNER keycloak;
REVOKE ALL ON DATABASE keycloak FROM PUBLIC;
SQL
psql_su -d keycloak -c 'REVOKE ALL ON SCHEMA public FROM PUBLIC; ALTER SCHEMA public OWNER TO keycloak;'

echo "torre-init: done"
