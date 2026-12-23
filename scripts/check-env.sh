#!/usr/bin/env bash
# Checks whether this machine meets the TORRE requirements (Etapa 0).
# Read-only: changes nothing. Compatible with macOS bash 3.2.
# Usage: scripts/check-env.sh   (exit 1 if a hard requirement fails)
set -u

MIN_VM_MIB=3500      # Docker VM should be ~4 GB
MIN_DISK_GIB=15      # images + build cache + volumes
BUDGET_MIB=3072      # sum of compose memory limits (docs/decisoes/0002)
HOST_PORTS="3000 4000 8180"   # web, bff, keycloak (127.0.0.1 only)
PROJECT=torre

fails=0
warns=0
ok()   { printf '  [ok]    %s\n' "$*"; }
bad()  { printf '  [FALHA] %s\n' "$*"; fails=$((fails + 1)); }
note() { printf '  [aviso] %s\n' "$*"; warns=$((warns + 1)); }

summary() {
  echo
  echo "Resultado: ${fails} falha(s), ${warns} aviso(s)."
  [ "$fails" -eq 0 ]
}

# Converts docker "396.4MiB" / "1.2GiB" / "512KiB" / "800B" into whole MiB.
to_mib() {
  echo "$1" | awk '{
    v = $1; u = $1;
    gsub(/[A-Za-z]+$/, "", v); gsub(/^[0-9.]+/, "", u);
    if (u == "GiB" || u == "GB") m = v * 1024;
    else if (u == "MiB" || u == "MB") m = v;
    else if (u == "KiB" || u == "kB" || u == "KB") m = v / 1024;
    else m = v / 1048576;
    printf "%d", m + 0.5
  }'
}

echo "== Host =="
arch=$(uname -m)
if [ "$arch" = "arm64" ] || [ "$arch" = "aarch64" ]; then ok "arquitetura ${arch}"; else note "arquitetura ${arch} (o projeto foi planejado para arm64)"; fi
if [ "$(uname -s)" = "Darwin" ]; then
  ram_gib=$(( $(sysctl -n hw.memsize) / 1073741824 ))
  ok "RAM física: ${ram_gib} GiB"
fi
avail_gib=$(( $(df -Pk . | awk 'NR==2 {print $4}') / 1048576 ))
if [ "$avail_gib" -ge "$MIN_DISK_GIB" ]; then ok "disco livre: ${avail_gib} GiB"; else bad "disco livre: ${avail_gib} GiB (mínimo ${MIN_DISK_GIB} GiB)"; fi
if command -v git >/dev/null 2>&1; then ok "$(git --version)"; else bad "git não encontrado"; fi
ok "bash ${BASH_VERSION}"

echo "== Docker =="
if ! command -v docker >/dev/null 2>&1; then bad "docker não encontrado"; summary; exit 1; fi
if ! docker info >/dev/null 2>&1; then bad "daemon do Docker parado: abra o Docker Desktop"; summary; exit 1; fi
ok "Docker Engine $(docker version --format '{{.Server.Version}}')"
if docker compose version >/dev/null 2>&1; then ok "$(docker compose version)"; else bad "docker compose v2 não encontrado"; fi
vm_arch=$(docker info --format '{{.Architecture}}')
case "$vm_arch" in
  aarch64|arm64) ok "VM do Docker em ${vm_arch} (nativo)" ;;
  *) note "VM do Docker em ${vm_arch}" ;;
esac
vm_mib=$(( $(docker info --format '{{.MemTotal}}') / 1048576 ))
if [ "$vm_mib" -ge "$MIN_VM_MIB" ]; then ok "memória da VM: ${vm_mib} MiB"; else bad "memória da VM: ${vm_mib} MiB (configure 4 GB no Docker Desktop)"; fi
ok "CPUs da VM: $(docker info --format '{{.NCPU}}')"

echo "== Outros contêineres em execução (fora do projeto ${PROJECT}) =="
others=$(docker ps --format '{{.Names}}|{{.Label "com.docker.compose.project"}}' | awk -F'|' -v p="$PROJECT" '$2 != p {print $1}')
other_mib=0
if [ -z "$others" ]; then
  ok "nenhum"
else
  for name in $others; do
    usage=$(docker stats --no-stream --format '{{.MemUsage}}' "$name" 2>/dev/null | awk '{print $1}')
    mib=$(to_mib "${usage:-0B}")
    other_mib=$((other_mib + mib))
    printf '          %-28s %6s MiB\n' "$name" "$mib"
  done
  free_mib=$((vm_mib - other_mib))
  if [ "$free_mib" -lt "$BUDGET_MIB" ]; then
    note "outros contêineres usam ${other_mib} MiB; sobram ~${free_mib} MiB e a TORRE precisa de até ${BUDGET_MIB} MiB"
  else
    ok "outros contêineres usam ${other_mib} MiB; sobram ~${free_mib} MiB"
  fi
fi

echo "== Portas no host (127.0.0.1) =="
if command -v lsof >/dev/null 2>&1; then
  for p in $HOST_PORTS; do
    holder=$(lsof -nP -iTCP:"$p" -sTCP:LISTEN 2>/dev/null | awk 'NR==2 {print $1}')
    if [ -z "$holder" ]; then ok "porta ${p} livre"; else bad "porta ${p} ocupada por ${holder}"; fi
  done
else
  note "lsof indisponível; portas não verificadas"
fi

summary
