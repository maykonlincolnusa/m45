"""Writes the occurrences of the central as TensorBoard logs: one run per domain, so the curves can be compared.

Reads CSV (kind, stage, opened_at, acknowledged_at, closed_at; instants in epoch seconds) from stdin and writes
to the folder given as argument. Every point keeps the real time of the fact: in TensorBoard choose the "Wall"
axis. No name, truck, lot or order enters: only kinds and times.

    export.py /out < occurrences.csv
"""

from __future__ import annotations

import csv
import os
import sys
import time

from tensorboard.compat.proto.event_pb2 import Event
from tensorboard.compat.proto.summary_pb2 import Summary, SummaryMetadata
from tensorboard.compat.proto.tensor_pb2 import TensorProto
from tensorboard.compat.proto.tensor_shape_pb2 import TensorShapeProto
from tensorboard.compat.proto.types_pb2 import DT_STRING
from tensorboard.summary.writer.event_file_writer import EventFileWriter

BY_KIND = {
    "SENSOR_SILENT": "1 temperatura", "SENSOR_DIVERGENCE": "1 temperatura", "EXCURSION": "2 excursao",
    "QUARANTINE": "3 quarentena", "SHIPMENT_FLAGGED": "3 quarentena", "ORDER_BLOCKED": "4 pedidos",
    "AUDIT_BROKEN": "6 auditoria", "TRUCK_WAIT": "7 patio", "DOCK_BLOCKED": "7 patio",
    "SERVICE_DOWN": "8 sistema", "MESSAGE_REFUSED": "8 sistema",
}
BY_STAGE = {"orders": "4 pedidos", "inventory": "5 qualidade", "yard": "7 patio"}
DOMAINS = sorted({*BY_KIND.values(), *BY_STAGE.values()})
SLICES = 120


def domain(kind: str, stage: str) -> str | None:
    """The same grouping as the report screen (services/web/lib/occurrences.js)."""
    return BY_STAGE.get(stage.split(".")[0]) if kind == "STAGE_SLOW" else BY_KIND.get(kind)


def number(text: str) -> float | None:
    return float(text) if text else None


def read(lines) -> dict[str, list[dict]]:
    found: dict[str, list[dict]] = {d: [] for d in DOMAINS}
    for row in csv.DictReader(lines):
        name = domain(row["kind"], row["stage"])
        if name:
            found[name].append({"opened": float(row["opened_at"]), "taken": number(row["acknowledged_at"]), "closed": number(row["closed_at"])})
    return found


def curves(items: list[dict], begin: float, end: float) -> dict[str, list[tuple[float, float]]]:
    """Points (instant, value) of each curve of one domain."""
    step = max(1.0, (end - begin) / SLICES)
    grid = [begin + i * step for i in range(SLICES + 1)]
    return {
        "1 em aberto": [(t, sum(1 for o in items if o["opened"] <= t and (o["closed"] is None or o["closed"] > t))) for t in grid],
        "2 total desde o inicio": [(t, sum(1 for o in items if o["opened"] <= t)) for t in grid],
        "3 segundos ate alguem assumir": sorted((o["taken"], o["taken"] - o["opened"]) for o in items if o["taken"] is not None),
        "4 segundos ate encerrar": sorted((o["closed"], o["closed"] - o["opened"]) for o in items if o["closed"] is not None),
    }


def middle(values: list[float]) -> str:
    s = sorted(values)
    return f"{(s[(len(s) - 1) // 2] + s[len(s) // 2]) / 2:.0f} s" if s else "—"


def table(found: dict[str, list[dict]]) -> str:
    out = ["| Domínio | Falhas | Em aberto | Tempo típico até encerrar |", "| --- | --- | --- | --- |"]
    for name, items in found.items():
        done = [o["closed"] - o["opened"] for o in items if o["closed"] is not None]
        out.append(f"| {name[2:]} | {len(items)} | {len(items) - len(done)} | {middle(done)} |")
    return "\n".join(out) + "\n\nDados simulados. Só entra aqui o que a central acompanhou desde que foi instalada."


def text(tag: str, body: str) -> Summary:
    meta = SummaryMetadata(plugin_data=SummaryMetadata.PluginData(plugin_name="text"))
    tensor = TensorProto(dtype=DT_STRING, string_val=[body.encode()], tensor_shape=TensorShapeProto(dim=[TensorShapeProto.Dim(size=1)]))
    return Summary(value=[Summary.Value(tag=tag, metadata=meta, tensor=tensor)])


def write(found: dict[str, list[dict]], out: str, now: float) -> int:
    begin = min((o["opened"] for items in found.values() for o in items), default=now - 60)
    points = 0
    for name, items in found.items():
        writer = EventFileWriter(os.path.join(out, name))
        for tag, series in curves(items, begin, now).items():
            for i, (at, value) in enumerate(series):
                writer.add_event(Event(wall_time=at, step=i, summary=Summary(value=[Summary.Value(tag=tag, simple_value=value)])))
                points += 1
        writer.close()
    writer = EventFileWriter(os.path.join(out, "0 resumo"))
    writer.add_event(Event(wall_time=now, step=0, summary=text("resumo", table(found))))
    writer.close()
    return points


if __name__ == "__main__":
    occurrences = read(sys.stdin)
    n = write(occurrences, sys.argv[1], time.time())
    print(f"relatório: {sum(map(len, occurrences.values()))} ocorrência(s) em {len(DOMAINS)} domínios, {n} pontos")
