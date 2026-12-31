#!/bin/bash
# One-shot job, on every start: creates what is missing in PostgreSQL and sets the passwords that came in
# the environment. An installation that already has data receives the database of a new service exactly
# like a new installation does. One database and two roles per service (docs/decisoes/0003):
#   <svc>_owner  owns the schema; used only by migrations
#   <svc>_app    used by the running service; DML only
# TimescaleDB stays ONLY in the telemetry database.
set -euo pipefail

export PGHOST="${PGHOST:-postgres}" PGPORT="${PGPORT:-5432}" PGUSER="${PGUSER:-postgres}"
: "${PGPASSWORD:?}"
# A statement that fails is written to the server log with its text: these carry passwords.
export PGOPTIONS="-c log_min_error_statement=panic -c log_statement=none"

psql_su() { psql -v ON_ERROR_STOP=1 --no-psqlrc --quiet "$@"; }

psql_su -d postgres <<'SQL'
REVOKE CONNECT ON DATABASE postgres FROM PUBLIC;
REVOKE CONNECT ON DATABASE template1 FROM PUBLIC;
SQL

# create_service <svc> <owner_password> <app_password> <app_table_privileges>
# The passwords reach psql through its environment, not through its command line.
create_service() {
  local svc="$1" privs="$4"
  echo "db-init: database ${svc} (app privileges: ${privs})"
  OWNER_PW="${2:?}" APP_PW="${3:?}" psql_su -d postgres -v svc="$svc" <<'SQL'
\getenv owner_pw OWNER_PW
\getenv app_pw APP_PW
SELECT format('CREATE ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE', :'svc' || '_owner')
 WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'svc' || '_owner') \gexec
SELECT format('CREATE ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE CONNECTION LIMIT 20', :'svc' || '_app')
 WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'svc' || '_app') \gexec
SELECT format('ALTER ROLE %I PASSWORD %L', :'svc' || '_owner', :'owner_pw') \gexec
SELECT format('ALTER ROLE %I PASSWORD %L', :'svc' || '_app', :'app_pw') \gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'svc', :'svc' || '_owner')
 WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname = :'svc') \gexec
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
create_service yard      "$PG_YARD_OWNER_PASSWORD"      "$PG_YARD_APP_PASSWORD"      "SELECT, INSERT, UPDATE, DELETE"
create_service alerts    "$PG_ALERTS_OWNER_PASSWORD"    "$PG_ALERTS_APP_PASSWORD"    "SELECT, INSERT, UPDATE, DELETE"
# Audit trail: the service role can only insert and read, enforced by the database.
create_service audit     "$PG_AUDIT_OWNER_PASSWORD"     "$PG_AUDIT_APP_PASSWORD"     "SELECT, INSERT"

echo "db-init: TimescaleDB (Apache 2 edition) only in the telemetry database"
psql_su -d telemetry -c 'SET client_min_messages = warning' -c 'CREATE EXTENSION IF NOT EXISTS timescaledb;'

echo "db-init: keycloak database"
KC_PW="${PG_KEYCLOAK_PASSWORD:?}" psql_su -d postgres <<'SQL'
\getenv pw KC_PW
SELECT 'CREATE ROLE keycloak LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE'
 WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'keycloak') \gexec
SELECT format('ALTER ROLE keycloak PASSWORD %L', :'pw') \gexec
SELECT 'CREATE DATABASE keycloak OWNER keycloak'
 WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname = 'keycloak') \gexec
REVOKE ALL ON DATABASE keycloak FROM PUBLIC;
SQL
psql_su -d keycloak -c 'REVOKE ALL ON SCHEMA public FROM PUBLIC' -c 'ALTER SCHEMA public OWNER TO keycloak'

echo "db-init: done"
