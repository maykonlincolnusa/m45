# Shared helpers for TORRE scripts. Source it; do not execute.
# Compatible with macOS bash 3.2 (no associative arrays, no ${var,,}).

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export COMPOSE_PARALLEL_LIMIT=1
export COMPOSE_BAKE=false
export COMPOSE_PROJECT_NAME=torre

log() { printf '[%s] %s\n' "$(date '+%H:%M:%S')" "$*"; }
die() { printf '[%s] ERRO: %s\n' "$(date '+%H:%M:%S')" "$*" >&2; exit 1; }

# Docker compose bound to this repository. ENV_FILE may point to .env.example for static checks.
compose() {
  docker compose --project-directory "$ROOT" -f "$ROOT/compose.yaml" \
    --env-file "${ENV_FILE:-$ROOT/.env}" "$@"
}

require_docker() {
  command -v docker >/dev/null 2>&1 || die "docker não encontrado"
  docker info >/dev/null 2>&1 || die "o daemon do Docker está parado: abra o Docker Desktop"
}

require_env() {
  [ -f "$ROOT/.env" ] || die "falta o .env: rode scripts/gen-env.sh"
}

# Docker's architecture name for this host's VM: arm64 or amd64.
docker_arch() {
  case "$(docker info --format '{{.Architecture}}')" in
    aarch64|arm64) echo arm64 ;;
    x86_64|amd64) echo amd64 ;;
    *) docker info --format '{{.Architecture}}' ;;
  esac
}

# Fails if any running TORRE container uses an image of another architecture (emulation).
check_running_arch() {
  want="$(docker_arch)"
  bad=0
  for c in $(compose ps -q); do
    # Inspect by reference (works with the containerd image store, unlike the config digest).
    img="$(docker inspect --format '{{.Config.Image}}' "$c")"
    arch="$(docker image inspect --format '{{.Architecture}}' "$img" 2>/dev/null || echo desconhecida)"
    name="$(docker inspect --format '{{.Name}}' "$c" | sed 's#^/##')"
    if [ "$arch" != "$want" ]; then
      printf '  [FALHA] %s usa imagem %s (esperado %s)\n' "$name" "$arch" "$want"
      bad=1
    fi
  done
  [ "$bad" -eq 0 ]
}

# Waits until every TORRE container is ready:
#   long-running service -> healthy (or running, if it has no healthcheck)
#   one-shot job (restart "no") -> exited with code 0
# Usage: wait_for_stack <timeout_seconds>
wait_for_stack() {
  timeout="$1"
  start="$(date +%s)"
  restarts_before="$(restart_counts)"
  while :; do
    pending=""
    failed=""
    for c in $(compose ps -a -q); do
      line="$(docker inspect --format '{{.Name}}|{{.State.Status}}|{{if .State.Health}}{{.State.Health.Status}}{{end}}|{{.State.ExitCode}}|{{.HostConfig.RestartPolicy.Name}}' "$c")"
      name="$(echo "$line" | cut -d'|' -f1 | sed 's#^/##')"
      status="$(echo "$line" | cut -d'|' -f2)"
      health="$(echo "$line" | cut -d'|' -f3)"
      code="$(echo "$line" | cut -d'|' -f4)"
      policy="$(echo "$line" | cut -d'|' -f5)"
      if [ "$policy" = "no" ]; then
        if [ "$status" = "exited" ]; then
          [ "$code" = "0" ] || failed="$failed $name(saiu com $code)"
        else
          pending="$pending $name"
        fi
      elif [ -n "$health" ]; then
        [ "$health" = "healthy" ] || pending="$pending $name($health)"
        [ "$status" = "exited" ] && failed="$failed $name(parou)"
      else
        [ "$status" = "running" ] || pending="$pending $name($status)"
      fi
    done
    if [ -n "$failed" ]; then
      log "falhou:$failed"
      return 1
    fi
    if [ -z "$pending" ]; then
      # Stability window: a service that is healthy now but crash-loops must not pass.
      sleep 10
      if [ "$(restart_counts)" != "$restarts_before" ]; then
        log "falhou: algum serviço reiniciou durante a subida"
        restart_counts | tr ' ' '\n' | sed 's/^/  /'
        return 1
      fi
      return 0
    fi
    if [ $(( $(date +%s) - start )) -ge "$timeout" ]; then
      log "tempo esgotado (${timeout}s); ainda aguardando:$pending"
      return 1
    fi
    sleep 3
  done
}

# "name=count name=count ..." for every TORRE container (used to detect crash loops).
restart_counts() {
  for c in $(compose ps -a -q); do
    docker inspect --format '{{.Name}}={{.RestartCount}}' "$c" | sed 's#^/##'
  done | sort | tr '\n' ' '
}
