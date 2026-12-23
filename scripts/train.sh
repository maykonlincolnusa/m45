#!/usr/bin/env bash
# Trains the early-warning model (docs/decisoes/0021-modelo-de-alerta-antecipado.md) in a container, on this
# machine, and writes the TensorBoard logs and the report to ml/tensorboard and ml/results.
#   scripts/train.sh
# TensorFlow needs more memory than is left beside the running stack (docs/decisoes/0002), so the stack must
# be stopped first (scripts/down.sh); scripts/up.sh brings it back afterwards.
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
. "$ROOT/scripts/lib.sh"

if [ -n "$(docker ps -q --filter "label=com.docker.compose.project=${COMPOSE_PROJECT_NAME}")" ]; then
  echo "train: a pilha da TORRE está no ar. Pare com scripts/down.sh antes de treinar (orçamento de memória)." >&2
  exit 1
fi
echo "[$(date +%H:%M:%S)] construindo a imagem de treino (os testes do gerador de dados rodam no build)"
docker build -q -f "$ROOT/ml/Dockerfile" -t torre/ml:local "$ROOT" >/dev/null || { echo "train: build falhou" >&2; exit 1; }
mkdir -p "$ROOT/ml/out"
echo "[$(date +%H:%M:%S)] treinando"
docker run --rm --name "${COMPOSE_PROJECT_NAME}-ml" --memory 1536m --read-only --tmpfs /tmp:size=64m \
  --cap-drop ALL --security-opt no-new-privileges --network none \
  -v "$ROOT/ml/out:/out" torre/ml:local --out /out
status=$?
if [ "$status" -eq 0 ]; then
  rm -rf "$ROOT/ml/results" "$ROOT/ml/tensorboard"
  mv "$ROOT/ml/out/results" "$ROOT/ml/results" && mv "$ROOT/ml/out/tensorboard" "$ROOT/ml/tensorboard"
  rmdir "$ROOT/ml/out" 2>/dev/null
  echo "[$(date +%H:%M:%S)] relatório: ml/results/relatorio.md; curvas: scripts/tensorboard.sh"
fi
exit "$status"
