#!/usr/bin/env bash
# Load test of the telemetry over MQTT (tests/load/test_telemetry_load.py) against the running stack.
#   scripts/load.sh                         steps of 60, 300, 600 and 1200 readings/s, 20 s each
#   LOAD_RATES=100,500 LOAD_SECONDS=30 scripts/load.sh
# Samples `docker stats` of telemetry, mosquitto and postgres every 2 s and prints the peaks at the end.
set -u
. "$(dirname "$0")/lib.sh"
require_docker
require_env

if [ -z "$(compose ps -q telemetry 2>/dev/null)" ]; then
  echo "load: a pilha não está no ar; rode scripts/up.sh antes" >&2
  exit 1
fi

compose --profile test build --quiet tests || { echo "load: a imagem de testes não foi construída" >&2; exit 1; }

samples="$(mktemp)"
trap 'rm -f "$samples"' EXIT
(
  while :; do
    docker stats --no-stream --format '{{.Name}} {{.MemUsage}} {{.CPUPerc}}' \
      "${COMPOSE_PROJECT_NAME}-telemetry-1" "${COMPOSE_PROJECT_NAME}-mosquitto-1" "${COMPOSE_PROJECT_NAME}-postgres-1" >>"$samples" 2>/dev/null
    sleep 2
  done
) &
sampler=$!

log "carga na telemetria: ${LOAD_RATES:-60,300,600,1200} leituras/s, ${LOAD_SECONDS:-20} s por degrau ($(uname -m), $(docker info --format '{{.NCPU}}') CPUs na VM do Docker)"
compose --profile test run --rm --no-deps \
  -e "LOAD_RATES=${LOAD_RATES:-60,300,600,1200}" -e "LOAD_SECONDS=${LOAD_SECONDS:-20}" \
  tests -m load -s
status=$?
kill "$sampler" 2>/dev/null
wait "$sampler" 2>/dev/null

log "picos medidos com docker stats a cada 2 s ($(wc -l <"$samples" | tr -d ' ') amostras):"
for svc in telemetry mosquitto postgres; do
  name="${COMPOSE_PROJECT_NAME}-${svc}-1"
  mem="$(grep "^$name " "$samples" | awk '{print $2}' | sed 's/MiB//' | sort -n | tail -1)"
  limit="$(grep "^$name " "$samples" | awk '{print $4}' | head -1)"
  cpu="$(grep "^$name " "$samples" | awk '{print $NF}' | tr -d '%' | sort -n | tail -1)"
  echo "   $svc: memória ${mem:-?} MiB (limite ${limit:-?}), CPU ${cpu:-?}%"
done
exit "$status"
