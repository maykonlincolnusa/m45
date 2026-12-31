#!/usr/bin/env bash
# Opens TensorBoard on the training logs of the early-warning model, at http://127.0.0.1:6006 (this machine only).
# Runs in the foreground; Ctrl+C stops and removes the container. Not part of the stack.
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
[ -d "$ROOT/ml/tensorboard" ] || { echo "tensorboard: sem logs; rode scripts/train.sh" >&2; exit 1; }
docker image inspect torre/report:local >/dev/null 2>&1 || docker build -q -f "$ROOT/tools/report/Dockerfile" -t torre/report:local "$ROOT" >/dev/null
echo "TensorBoard em http://127.0.0.1:6006 (Ctrl+C para parar)"
exec docker run --rm --name torre-tensorboard --memory 384m --read-only --tmpfs /tmp:size=64m --cap-drop ALL \
  --security-opt no-new-privileges -p 127.0.0.1:6006:6006 -v "$ROOT/ml/tensorboard:/logs:ro" \
  --entrypoint tensorboard torre/report:local --logdir /logs --host 0.0.0.0 --port 6006
