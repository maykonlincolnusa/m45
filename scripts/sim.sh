#!/usr/bin/env bash
# Sends a command to the simulator of the fictitious warehouse (internal API, no published port).
#   scripts/sim.sh status
#   scripts/sim.sh normal
#   scripts/sim.sh cooling-failure CF-01
#   scripts/sim.sh sensor-offline cf01-s2
#   scripts/sim.sh sensor-drift cf02-s1
#   scripts/sim.sh door-open CF-01
#   scripts/sim.sh truck-arrival [CAM-103]
#   scripts/sim.sh rush-hour
#   scripts/sim.sh reader-offline doca-02
set -eu
. "$(dirname "$0")/lib.sh"
require_docker
require_env
[ $# -ge 1 ] || { sed -n '2,11p' "$0"; exit 2; }
[ -n "$(compose ps -q simulator 2>/dev/null)" ] || die "o simulador não está no ar: rode scripts/up.sh"
log "simulador: $*"
compose exec -T simulator python -I /app/simctl.py "$@"
