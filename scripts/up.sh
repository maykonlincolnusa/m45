#!/usr/bin/env bash
# Starts TORRE and waits until every service is healthy.
# Usage: scripts/up.sh [profile ...]     e.g. scripts/up.sh obs
# Builds images ONE AT A TIME before starting (memory: docs/decisoes/0002).
set -eu
. "$(dirname "$0")/lib.sh"

require_docker
"$ROOT/scripts/gen-env.sh"   # creates .env, or only appends the keys that are missing from it
"$ROOT/scripts/check-compose.sh" >/dev/null || die "compose.yaml reprovado em scripts/check-compose.sh"

pargs=""
for p in "$@"; do pargs="$pargs --profile $p"; done

# Memory headroom inside the Docker VM, ignoring TORRE's own containers.
vm_mib=$(( $(docker info --format '{{.MemTotal}}') / 1048576 ))
other_mib=0
for c in $(docker ps -q); do
  proj="$(docker inspect --format '{{index .Config.Labels "com.docker.compose.project"}}' "$c")"
  [ "$proj" = "$COMPOSE_PROJECT_NAME" ] && continue
  usage="$(docker stats --no-stream --format '{{.MemUsage}}' "$c" | awk '{print $1}')"
  mib="$(echo "$usage" | awk '{v=$1; u=$1; gsub(/[A-Za-z]+$/,"",v); gsub(/^[0-9.]+/,"",u);
         if(u=="GiB")v*=1024; else if(u=="KiB")v/=1024; else if(u=="B")v/=1048576; printf "%d", v}')"
  other_mib=$((other_mib + mib))
done
need_mib="$(ENV_FILE="$ROOT/.env.example" compose $pargs config | awk '/^    mem_limit:/ {v=$2; gsub(/"/,"",v); t+=v} END {printf "%d", t/1048576}')"
if [ $((vm_mib - other_mib)) -lt "$need_mib" ]; then
  die "memória insuficiente na VM do Docker: ${vm_mib} MiB, outros contêineres usam ${other_mib} MiB, a TORRE precisa de até ${need_mib} MiB. Pare outros contêineres e tente de novo."
fi

log "construindo imagens, uma de cada vez"
build_svcs="$(compose $pargs config | awk '
  /^[a-z]/ { sec = $1 }
  sec == "services:" && /^  [a-z0-9-]+:$/ { s = $1; sub(/:$/, "", s) }
  sec == "services:" && /^    build:/ { print s }')"
for svc in $build_svcs; do
  log "  build: $svc"
  compose $pargs build --quiet "$svc"
done

log "subindo (limites somam até ${need_mib} MiB)"
compose $pargs up -d --remove-orphans
log "aguardando todos os serviços ficarem saudáveis (até 300 s)"
if ! wait_for_stack 300; then
  compose $pargs ps -a --format 'table {{.Service}}\t{{.Status}}'
  die "a TORRE não ficou saudável; veja os logs com: docker compose -p torre logs <serviço>"
fi

log "conferindo a arquitetura das imagens em execução ($(docker_arch))"
check_running_arch || die "há contêiner rodando com imagem de outra arquitetura (emulação)"

compose $pargs ps --format 'table {{.Service}}\t{{.Status}}'
log "TORRE no ar"
