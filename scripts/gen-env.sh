#!/usr/bin/env bash
# Creates .env from .env.example, with a random value for every *_PASSWORD and *_SECRET.
# An existing .env is kept: only keys missing from it are appended (new stages add keys).
# --force recreates it from scratch (this invalidates existing volumes).
set -eu
. "$(dirname "$0")/lib.sh"

force=0
[ "${1:-}" = "--force" ] && force=1

target="$ROOT/.env"

random_secret() {
  # 32 alphanumeric characters from the kernel CSPRNG; portable to macOS and Linux.
  LC_ALL=C tr -dc 'A-Za-z0-9' </dev/urandom | head -c 32
}

if [ -f "$target" ] && [ "$force" -eq 0 ]; then
  added=0
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
      \#*|'') continue ;;
    esac
    key="${line%%=*}"
    if ! grep -q "^${key}=" "$target"; then
      case "$line" in
        *_PASSWORD=*|*_SECRET=*) printf '%s=%s\n' "$key" "$(random_secret)" >>"$target" ;;
        *) printf '%s\n' "$line" >>"$target" ;;
      esac
      log "  chave nova no .env: ${key}"
      added=$((added + 1))
    fi
  done <"$ROOT/.env.example"
  chmod 600 "$target"
  log ".env já existia; ${added} chave(s) nova(s) acrescentada(s) (use --force para recriar)"
  exit 0
fi

umask 077
tmp="$(mktemp "$ROOT/.env.XXXXXX")"
count=0
while IFS= read -r line || [ -n "$line" ]; do
  case "$line" in
    \#*|'') printf '%s\n' "$line" >>"$tmp" ;;
    *_PASSWORD=*|*_SECRET=*)
      key="${line%%=*}"
      printf '%s=%s\n' "$key" "$(random_secret)" >>"$tmp"
      count=$((count + 1))
      ;;
    *) printf '%s\n' "$line" >>"$tmp" ;;
  esac
done <"$ROOT/.env.example"
mv "$tmp" "$target"
chmod 600 "$target"
log ".env criado com ${count} segredos aleatórios (permissão 600, fora do Git)"
