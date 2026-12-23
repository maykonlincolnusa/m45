#!/usr/bin/env bash
# Stops TORRE (all profiles). Keeps volumes, so data survives.
set -eu
. "$(dirname "$0")/lib.sh"
require_docker
require_env
compose --profile '*' down --remove-orphans
log "TORRE parada (dados mantidos; use scripts/reset.sh para apagar)"
