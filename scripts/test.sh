#!/usr/bin/env bash
# Runs every automated check that exists so far, all inside containers.
#   scripts/test.sh            static checks + tests against the running stack
#   scripts/test.sh --static   only checks that need no running stack (what CI runs first)
set -u
. "$(dirname "$0")/lib.sh"
require_docker

static_only=0
[ "${1:-}" = "--static" ] && static_only=1

failures=0
step() { log "== $*"; }
ok_or_fail() {
  if [ "$1" -eq 0 ]; then log "   ok: $2"; else log "   FALHOU: $2"; failures=$((failures + 1)); fi
}

[ -f "$ROOT/.env" ] || "$ROOT/scripts/gen-env.sh"

step "compose: orçamento de memória e portas"
"$ROOT/scripts/check-compose.sh"; ok_or_fail $? "check-compose"

step "protobuf: buf lint"
docker run --rm --network none --read-only --tmpfs /root/.cache \
  -v "$ROOT/contracts/proto:/workspace:ro" -w /workspace \
  bufbuild/buf:1.76.0@sha256:d81ef436d89faaffda2f5241ebccc9e4a5a9c3aed626a2dab1a54086b01487ed lint
ok_or_fail $? "buf lint"

step "imagem de testes"
compose --profile test build --quiet tests; ok_or_fail $? "build tests"

step "contratos e seed (pytest -m static)"
compose --profile test run --rm --no-deps tests -m static; ok_or_fail $? "pytest static"

if [ "$static_only" -eq 0 ]; then
  if [ -z "$(compose ps -q postgres 2>/dev/null)" ]; then
    log "a pilha não está no ar: rode scripts/up.sh antes (ou use --static)"
    exit 1
  fi

  step "tópicos no Redpanda"
  topics="$(compose exec -T redpanda rpk topic list --format json)"
  expected="audit.actions.v1 dlq.v1 inventory.events.v1 orders.events.v1 telemetry.events.v1"
  got="$(printf '%s' "$topics" | grep -o '"name":"[^"]*"' | cut -d'"' -f4 | sort | tr '\n' ' ' | sed 's/ $//')"
  echo "   tópicos: $got"
  [ "$got" = "$expected" ]; ok_or_fail $? "exatamente os 5 tópicos da Fase 1"
  auto="$(compose exec -T redpanda rpk cluster config get auto_create_topics_enabled)"
  echo "   auto_create_topics_enabled: $auto"
  [ "$auto" = "false" ]; ok_or_fail $? "criação automática de tópicos desligada"
  for t in $expected; do
    desc="$(compose exec -T redpanda rpk topic describe "$t" -c)"
    printf '%s\n' "$desc" | grep -Eq 'cleanup.policy +delete' && printf '%s\n' "$desc" | grep -Eq 'retention.ms +604800000'
    ok_or_fail $? "$t: delete (sem compaction) e retenção de 7 dias"
  done

  step "infraestrutura (pytest -m infra)"
  compose --profile test run --rm --no-deps tests -m infra; ok_or_fail $? "pytest infra"

  step "aceite (pytest -m acceptance, perfil demo)"
  compose --profile test run --rm --no-deps tests -m acceptance; ok_or_fail $? "pytest acceptance"

  sim_clock() {
    compose exec -T simulator python -I -c \
      'from datetime import datetime, timezone; print(datetime.now(timezone.utc).isoformat(timespec="milliseconds"))'
  }
  step "telemetria: SIGTERM sem perder leitura"
  compose stop -t 15 telemetry >/dev/null 2>&1
  # The window starts after the stop returns: everything published from here on was not received.
  # Instants come from the simulator, the clock that stamps sensor_time (the host clock differs
  # from the Docker VM by fractions of a second), with milliseconds.
  down_from="$(sim_clock)"
  log "   telemetria parada com SIGTERM às ${down_from}; o simulador continua publicando por 12 s"
  sleep 12
  down_to="$(sim_clock)"
  compose start telemetry >/dev/null 2>&1
  wait_for_stack 120 && sleep 8
  compose --profile test run --rm --no-deps -e DOWN_FROM="$down_from" -e DOWN_TO="$down_to" tests -m restart
  ok_or_fail $? "nenhuma leitura perdida com a telemetria parada"

  step "estoque parado durante a excursão (aceite 9)"
  compose stop -t 15 inventory >/dev/null 2>&1
  log "   estoque parado com SIGTERM; a câmara CF-01 vai esquentar com ele parado"
  compose --profile test run --rm --no-deps -e TORRE_ORCHESTRATED=1 tests -m inventory_down
  part1=$?
  compose start inventory >/dev/null 2>&1
  wait_for_stack 120
  compose --profile test run --rm --no-deps -e TORRE_ORCHESTRATED=1 tests -m inventory_back
  part2=$?
  [ "$part1" -eq 0 ] && [ "$part2" -eq 0 ]; ok_or_fail $? "quarentena aplicada depois da volta do estoque, sem perda"

  step "arquitetura das imagens em execução ($(docker_arch))"
  check_running_arch; ok_or_fail $? "sem emulação"

  step "consumo de memória (docker stats)"
  docker stats --no-stream --format 'table {{.Name}}\t{{.MemUsage}}\t{{.MemPerc}}' $(compose ps -q)
fi

echo
if [ "$failures" -eq 0 ]; then log "TODOS OS TESTES PASSARAM"; exit 0; fi
log "${failures} verificação(ões) falharam"
exit 1
