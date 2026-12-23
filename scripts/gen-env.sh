#!/usr/bin/env bash
# Creates .env from .env.example, with a random value for every *_PASSWORD and *_SECRET.
# Does not overwrite an existing .env (use --force to recreate; this invalidates existing volumes).
set -eu
. "$(dirname "$0")/lib.sh"

force=0
[ "${1:-}" = "--force" ] && force=1

target="$ROOT/.env"
if [ -f "$target" ] && [ "$force" -eq 0 ]; then
  log ".env já existe; nada a fazer (use --force para recriar)"
  exit 0
fi

random_secret() {
  # 32 alphanumeric characters from the kernel CSPRNG; portable to macOS and Linux.
  LC_ALL=C tr -dc 'A-Za-z0-9' </dev/urandom | head -c 32
}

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
