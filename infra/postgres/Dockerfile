# PostgreSQL 18 + TimescaleDB 2.24.0 Apache 2 edition (same TimescaleDB version Azure offers; docs/decisoes/0001).
# The upstream init scripts are removed on purpose:
#   000_install_timescaledb.sh installs the extension in template1/postgres (we want it ONLY in telemetry)
#     and calls alter_job, which the Apache edition does not have;
#   001_timescaledb_tune.sh rewrites memory settings (ours come from compose.yaml).
# Databases and roles are created by the db-init job (torre-init.sh), on every start.
# Hardening (docs/decisoes/0008): the pinned base dates from 2026-01, so OS packages are upgraded,
# and unused Go binaries are removed (gosu: we never run as root; tune and parallel-copy: not used).
FROM timescale/timescaledb:2.24.0-pg18-oss@sha256:fde97195e749b8574e37c4331b2c1af175d92a1d13ee42025db91e9bd2698f32
USER root
RUN apk upgrade --no-cache \
 && rm -f /usr/local/bin/gosu \
          /usr/local/bin/timescaledb-tune \
          /usr/local/bin/timescaledb-parallel-copy \
          /docker-entrypoint-initdb.d/000_install_timescaledb.sh \
          /docker-entrypoint-initdb.d/001_timescaledb_tune.sh
USER postgres
