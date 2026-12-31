#!/usr/bin/env bash
# Runs every automated check that exists so far, all inside containers.
#   scripts/test.sh            static checks + tests against the running stack
#   scripts/test.sh --static   only checks that need no running stack (what CI runs first)
#   scripts/test.sh --keep-data  run against the current data instead of starting from clean data
# By default the tests against the stack start from clean data: TORRE's own volumes are deleted and the
# stack comes back with the seed, so every run starts from the same state (as in CI). Images are kept.
set -u
. "$(dirname "$0")/lib.sh"
require_docker

static_only=0
keep_data=0
for a in "$@"; do
  case "$a" in
    --static) static_only=1 ;;
    --keep-data) keep_data=1 ;;
    *) die "opção desconhecida: $a (use --static ou --keep-data)" ;;
  esac
done

failures=0
step() { log "== $*"; }
ok_or_fail() {
  if [ "$1" -eq 0 ]; then log "   ok: $2"; else log "   FALHOU: $2"; failures=$((failures + 1)); fi
}

"$ROOT/scripts/gen-env.sh"   # creates .env, or only appends the keys that are missing from it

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

if [ "$static_only" -eq 0 ] && [ "$keep_data" -eq 0 ]; then
  step "dados limpos: apaga só os volumes da TORRE e sobe de novo com o seed (--keep-data para pular)"
  compose --profile '*' down --volumes --remove-orphans && "$ROOT/scripts/up.sh"
  ok_or_fail $? "pilha no ar com dados limpos"
fi

if [ "$static_only" -eq 0 ]; then
  if [ -z "$(compose ps -q postgres 2>/dev/null)" ]; then
    log "a pilha não está no ar: rode scripts/up.sh antes (ou use --static)"
    exit 1
  fi

  step "tópicos no Redpanda"
  topics="$(compose exec -T redpanda rpk topic list --format json)"
  expected="alerts.events.v1 audit.actions.v1 dlq.v1 inventory.events.v1 orders.events.v1 telemetry.events.v1 yard.events.v1"
  got="$(printf '%s' "$topics" | grep -o '"name":"[^"]*"' | cut -d'"' -f4 | sort | tr '\n' ' ' | sed 's/ $//')"
  echo "   tópicos: $got"
  [ "$got" = "$expected" ]; ok_or_fail $? "exatamente os 7 tópicos do catálogo"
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

  step "segurança (pytest -m security): portas internas, tokens, entradas hostis, vazamento em respostas"
  compose --profile test run --rm --no-deps tests -m security; ok_or_fail $? "pytest security"

  step "painel (pytest -m web): build de produção, CSP com nonce, cabeçalhos, sem modo de desenvolvimento"
  # The panel is only on the edge network: the same test image runs there, read-only and without capabilities.
  docker run --rm --network "${COMPOSE_PROJECT_NAME}_edge" --read-only --tmpfs /tmp:size=16m --memory 128m \
    --cap-drop ALL --security-opt no-new-privileges torre/tests:local web -m web; ok_or_fail $? "pytest web"

  step "segurança: portas publicadas na máquina"
  published="$(docker ps --filter "label=com.docker.compose.project=$COMPOSE_PROJECT_NAME" --format '{{.Names}} {{.Ports}}' | grep -- '->' || true)"
  printf '%s\n' "${published:-   (nenhuma)}" | sed 's/^/   /'
  bad="$(printf '%s\n' "$published" | grep -- '->' | tr ',' '\n' | grep -- '->' | grep -Ev '^ *([a-z0-9-]+ )?127\.0\.0\.1:(3000|4000|8180)->' || true)"
  [ -z "$bad" ]; ok_or_fail $? "só web, bff e Keycloak, e só em 127.0.0.1"

  sim_clock() {
    compose exec -T simulator python -I -c \
      'from datetime import datetime, timezone; print(datetime.now(timezone.utc).isoformat(timespec="milliseconds"))'
  }
  step "telemetria e pátio: SIGTERM sem perder leitura nem chegada de caminhão"
  compose stop -t 15 telemetry yard >/dev/null 2>&1
  # The window starts after the stop returns: everything published from here on was not received.
  # Instants come from the simulator, the clock that stamps sensor_time (the host clock differs
  # from the Docker VM by fractions of a second), with milliseconds.
  down_from="$(sim_clock)"
  log "   telemetria e pátio parados com SIGTERM às ${down_from}; o simulador continua publicando por 22 s"
  "$ROOT/scripts/sim.sh" truck-arrival | sed 's/^/   /'
  sleep 22  # enough for the alerts central to notice the silence (three questions, one every 5 s)
  down_to="$(sim_clock)"
  compose start telemetry yard >/dev/null 2>&1
  wait_for_stack 120 && sleep 8
  compose --profile test run --rm --no-deps -e DOWN_FROM="$down_from" -e DOWN_TO="$down_to" tests -m restart
  ok_or_fail $? "nenhuma leitura nem chegada perdida com os serviços parados"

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

  step "aceite 1: cena completa pelo painel, num navegador de verdade (Chromium)"
  "$ROOT/scripts/demo.sh"; ok_or_fail $? "cena completa no navegador"

  step "painel no navegador: serviço sem resposta, falha durante a digitação e tela de celular"
  "$ROOT/scripts/demo.sh" --panel; ok_or_fail $? "comportamento do painel"

  step "segurança: nenhum segredo, token ou senha nos logs dos contêineres"
  logs="$(compose logs --no-color --no-log-prefix 2>/dev/null)"
  leaks=0
  while IFS='=' read -r key value; do
    case "$key" in ''|\#*) continue ;; esac
    [ "${#value}" -ge 12 ] || continue
    if printf '%s' "$logs" | grep -qF -- "$value"; then
      log "   o valor de $key aparece nos logs"
      leaks=$((leaks + 1))
    fi
  done <"$ROOT/.env"
  for pattern in 'eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}' '[Bb]earer [A-Za-z0-9._-]{20,}' 'client_secret=' 'password='; do
    n="$(printf '%s' "$logs" | grep -Ec -- "$pattern" || true)"
    if [ "$n" -gt 0 ]; then log "   padrão '$pattern' aparece $n vez(es) nos logs"; leaks=$((leaks + 1)); fi
  done
  log "   $(printf '%s\n' "$logs" | wc -l | tr -d ' ') linhas de log varridas"
  [ "$leaks" -eq 0 ]; ok_or_fail $? "logs sem segredo"

  step "arquitetura das imagens em execução ($(docker_arch))"
  check_running_arch; ok_or_fail $? "sem emulação"

  step "consumo de memória (docker stats)"
  docker stats --no-stream --format 'table {{.Name}}\t{{.MemUsage}}\t{{.MemPerc}}' $(compose ps -q)
fi

echo
if [ "$failures" -eq 0 ]; then log "TODOS OS TESTES PASSARAM"; exit 0; fi
log "${failures} verificação(ões) falharam"
exit 1
