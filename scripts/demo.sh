#!/usr/bin/env bash
# Full scene (acceptance test 1) through the panel, in a real browser, printing each step with its time.
#   scripts/demo.sh           runs the scene (Chromium without a window, in a container)
#   scripts/demo.sh --video   also records the screen, with captions in pt-BR, to demo/cena-completa.webm
#   scripts/demo.sh --screenshots   also saves screenshots of the screens to docs/imagens (README)
#   scripts/demo.sh --panel   only checks how the panel behaves when a service fails or the screen is small
# Needs the stack up (scripts/up.sh). Inside the container the browser reaches the panel, the API and
# Keycloak at localhost, exactly as a person on this machine does (tests/e2e/forward.py).
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
. "$ROOT/scripts/lib.sh"

video=0
shots=0
marker=scene
for a in "$@"; do
  case "$a" in
    --video) video=1 ;;
    --screenshots) shots=1 ;;
    --panel) marker=panel ;;
    *) echo "demo: opção desconhecida: $a (use --video, --screenshots ou --panel)" >&2; exit 1 ;;
  esac
done

for svc in web bff keycloak; do
  state="$(docker inspect -f '{{.State.Health.Status}}' "${COMPOSE_PROJECT_NAME}-${svc}-1" 2>/dev/null || echo ausente)"
  if [ "$state" != "healthy" ]; then
    echo "demo: o serviço $svc não está saudável ($state). Rode scripts/up.sh antes." >&2
    exit 1
  fi
done

docker build -q -t torre/e2e:local "$ROOT/tests/e2e" >/dev/null || { echo "demo: a imagem do navegador não foi construída" >&2; exit 1; }

# Only the three demonstration passwords enter the container.
set -a
. "$ROOT/.env"
set +a
# Times in the steps and on screen follow this machine's timezone.
tz="$(readlink /etc/localtime 2>/dev/null | sed 's|.*/zoneinfo/||')"
[ -n "$tz" ] || tz=UTC
# 688 MiB: with the default stack running (2368 MiB of limits), the sum stays under the 3072 MiB ceiling
# (docs/decisoes/0002-orcamento-de-memoria.md). Read-only root; the browser writes only to tmpfs.
args=(--rm --name "${COMPOSE_PROJECT_NAME}-e2e" --network "${COMPOSE_PROJECT_NAME}_edge" --memory 688m --shm-size 128m
      --read-only --tmpfs /tmp:size=160m --tmpfs /home/pwuser:size=32m --cap-drop ALL --security-opt no-new-privileges
      -e "TZ=$tz" -e DEMO_MANAGER_PASSWORD -e DEMO_QUALITY_PASSWORD -e DEMO_OPERATOR_PASSWORD)
if [ "$shots" -eq 1 ]; then
  mkdir -p "$ROOT/docs/imagens"
  args+=(-e SHOT_DIR=/shots -v "$ROOT/docs/imagens:/shots")
fi
if [ "$video" -eq 1 ]; then
  mkdir -p "$ROOT/demo"
  args+=(-e VIDEO_DIR=/out -e "SCENE_PAUSE=${SCENE_PAUSE:-3}" -v "$ROOT/demo:/out")
fi
if [ "$marker" = "scene" ]; then
  echo "[$(date +%H:%M:%S)] cena completa pelo painel, num navegador de verdade (Chromium em contêiner)"
else
  echo "[$(date +%H:%M:%S)] painel com serviço mudo, falha no meio da digitação e tela de celular (Chromium em contêiner)"
fi
docker run "${args[@]}" torre/e2e:local -m "$marker" -s -q
