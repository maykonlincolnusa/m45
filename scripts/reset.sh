#!/usr/bin/env bash
# Deletes TORRE's containers, volumes and locally built images, then starts from scratch.
# Touches only the "torre" compose project. Asks for confirmation unless --yes is given.
# Usage: scripts/reset.sh [--yes] [--new-secrets] [profile ...]
set -eu
. "$(dirname "$0")/lib.sh"
require_docker

yes=0
new_secrets=0
profiles=""
for a in "$@"; do
  case "$a" in
    --yes) yes=1 ;;
    --new-secrets) new_secrets=1 ;;
    *) profiles="$profiles $a" ;;
  esac
done

if [ "$yes" -ne 1 ]; then
  printf 'Isto apaga TODOS os dados da TORRE (bancos, tópicos, sessões). Continuar? [s/N] '
  read -r answer
  case "$answer" in s|S|sim|SIM) ;; *) log "cancelado"; exit 1 ;; esac
fi

if [ -f "$ROOT/.env" ]; then
  compose --profile '*' down --volumes --remove-orphans --rmi local
else
  ENV_FILE="$ROOT/.env.example" compose --profile '*' down --volumes --remove-orphans --rmi local
fi
[ "$new_secrets" -eq 1 ] && "$ROOT/scripts/gen-env.sh" --force

# shellcheck disable=SC2086
"$ROOT/scripts/up.sh" $profiles
