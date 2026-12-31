#!/usr/bin/env bash
# Report of failures per domain in TensorBoard, at http://127.0.0.1:6006 (this machine only).
#   scripts/report.sh                exports the occurrences and opens TensorBoard (Ctrl+C stops it)
#   scripts/report.sh --export-only  only writes the logs to reports/tensorboard
# The same numbers are on the panel, in the screen "Relatório". Needs the stack up (scripts/up.sh).
set -u
. "$(dirname "$0")/lib.sh"
open=1
case "${1:-}" in
  "") ;;
  --export-only) open=0 ;;
  *) die "opção desconhecida: $1 (use --export-only)" ;;
esac
require_docker
require_env
[ -n "$(compose ps -q --status running postgres 2>/dev/null)" ] || die "a pilha não está no ar: rode scripts/up.sh antes"
docker build -q -f "$ROOT/tools/report/Dockerfile" -t torre/report:local "$ROOT" >/dev/null || die "a imagem do relatório não foi construída"

out="$ROOT/reports/tensorboard"
rm -rf "$out" && mkdir -p "$out" || exit 1
# Read only, and only kinds and times: no name, truck, lot or order leaves the database.
compose exec -T postgres psql -U postgres -d alerts -v ON_ERROR_STOP=1 --no-psqlrc -q -c "COPY (
  SELECT kind, CASE WHEN kind = 'STAGE_SLOW' THEN split_part(subject, '/', 1) ELSE '' END AS stage,
         extract(epoch FROM opened_at) AS opened_at, extract(epoch FROM acknowledged_at) AS acknowledged_at,
         extract(epoch FROM closed_at) AS closed_at
    FROM occurrences WHERE opened_at >= (SELECT watching_since FROM installation) ORDER BY opened_at
  ) TO STDOUT WITH (FORMAT csv, HEADER)" >"$ROOT/reports/occurrences.csv" || die "as ocorrências não foram lidas"
docker run --rm -i --user "$(id -u):$(id -g)" --network none --memory 256m --read-only --tmpfs /tmp:size=16m --cap-drop ALL \
  --security-opt no-new-privileges -v "$out:/out" torre/report:local /out <"$ROOT/reports/occurrences.csv" || die "o relatório não foi escrito"
[ "$open" -eq 1 ] || exit 0
echo "TensorBoard em http://127.0.0.1:6006 (Ctrl+C para parar). Em Settings, use o eixo Wall para ver as horas."
exec docker run --rm --name torre-tensorboard --memory 384m --read-only --tmpfs /tmp:size=64m --cap-drop ALL \
  --security-opt no-new-privileges -p 127.0.0.1:6006:6006 -v "$out:/logs:ro" \
  --entrypoint tensorboard torre/report:local --logdir /logs --host 0.0.0.0 --port 6006
