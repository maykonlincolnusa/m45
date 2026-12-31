#!/usr/bin/env bash
# Static checks on compose.yaml with ALL profiles enabled:
#   1. every service has a memory limit;
#   2. the sum of limits is <= 3072 MiB (docs/decisoes/0002);
#   3. only web, bff and keycloak publish ports, and only on 127.0.0.1;
#   4. every other service is only on the internal network, with no route to the internet (docs/decisoes/0022).
# Uses .env.example, so it runs without secrets (CI included).
set -eu
. "$(dirname "$0")/lib.sh"

BUDGET_MIB=3072
ALLOWED_PORT_SERVICES=" web bff keycloak "

cfg="$(ENV_FILE="$ROOT/.env.example" compose --profile '*' config)"

report="$(printf '%s\n' "$cfg" | awk -v budget="$BUDGET_MIB" -v allowed="$ALLOWED_PORT_SERVICES" '
  /^[a-z]/ { section = $1; svc = ""; net = ""; innets = 0; next }
  section == "services:" && /^  [a-z0-9-]+:$/ {
    svc = $1; sub(/:$/, "", svc); order[++n] = svc; innets = 0; next
  }
  section == "services:" && svc != "" && /^    [a-z_]+:/ { innets = ($1 == "networks:") }
  section == "services:" && svc != "" && innets && /^      [a-z0-9_-]+:/ {
    v = $1; sub(/:$/, "", v); nets[svc] = nets[svc] " " v
  }
  section == "networks:" && /^  [a-z0-9_-]+:/ { net = $1; sub(/:$/, "", net) }
  section == "networks:" && net != "" && /^    internal: true/ { internal[net] = 1 }
  section == "services:" && svc != "" && /^    mem_limit:/ {
    v = $2; gsub(/"/, "", v); mem[svc] = v / 1048576; next
  }
  section == "services:" && svc != "" && /host_ip:/ { ip[svc] = $2 }
  section == "services:" && svc != "" && /published:/ { pub[svc] = pub[svc] " " $2 }
  END {
    fails = 0; total = 0
    printf "  %-14s %10s  %s\n", "serviço", "limite MiB", "portas no host"
    for (i = 1; i <= n; i++) {
      s = order[i]
      ports = (s in pub) ? ip[s] ":" pub[s] : "-"
      gsub(/"/, "", ports)
      if (!(s in mem)) { printf "  [FALHA] %s sem mem_limit\n", s; fails++; continue }
      total += mem[s]
      printf "  %-14s %10d  %s\n", s, mem[s], ports
      if (s in pub) {
        if (index(allowed, " " s " ") == 0) { printf "  [FALHA] %s não pode publicar porta\n", s; fails++ }
        if (ip[s] != "127.0.0.1") { printf "  [FALHA] %s publica porta fora de 127.0.0.1\n", s; fails++ }
      }
      k = split(nets[s], list, " ")
      if (k == 0) { printf "  [FALHA] %s sem rede declarada\n", s; fails++ }
      for (j = 1; j <= k; j++) {
        if (!(list[j] in internal) && index(allowed, " " s " ") == 0) {
          printf "  [FALHA] %s está na rede %s, que tem saída para a internet\n", s, list[j]; fails++
        }
      }
    }
    printf "  %-14s %10d  (teto %d MiB, todos os profiles)\n", "TOTAL", total, budget
    if (total > budget) { printf "  [FALHA] soma dos limites acima do teto\n"; fails++ }
    printf "FAILS=%d\n", fails
  }')"

printf '%s\n' "$report" | grep -v '^FAILS='
fails="$(printf '%s\n' "$report" | sed -n 's/^FAILS=//p')"
if [ "$fails" -ne 0 ]; then
  echo "check-compose: ${fails} falha(s)"
  exit 1
fi
echo "check-compose: ok"
