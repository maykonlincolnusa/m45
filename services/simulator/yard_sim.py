"""Simulated trucks of the fictitious yard, seen by the readers of the gate and of the docks.

The simulator decides nothing about the yard. A truck arrives when a person asks for it; from then on it obeys the
displays, as a driver would: it goes to the dock that calls it, leaves the dock when the operation should end, and
leaves the site when the gate shows it as released. Only the trucks of the simulated fleet (seed) move by themselves.
"""

from __future__ import annotations

import json
import logging
import threading
import time
import uuid
from dataclasses import dataclass
from datetime import datetime, timedelta, timezone

log = logging.getLogger("simulator")

COMMANDS = {"truck-arrival", "rush-hour", "reader-offline"}

DRIVE_S = 3.0        # from the call to the dock
EXIT_S = 3.0         # from the release to the gate
GIVE_UP_S = 480.0    # a driver nobody calls goes away (24 hours of the demonstration's fast clock)
RUSH_TRUCKS = 6      # a rush hour is six trucks...
RUSH_GAP_S = 2.0     # ...one every 2 seconds
RESEND_S = 5.0       # the display did not change: the reading may have been lost
MAX_SENDS = 3
FRESH_S = 25.0       # the yard repeats its displays every 10 seconds
BOARD_TOPIC = "torre/v1/yard/board/+"
NAMESPACE = uuid.UUID("0d9a4c52-3b1e-4f6a-8c7d-2e5f60718293")


class Conflict(ValueError):
    """The command is right but cannot be done now (HTTP 409)."""


@dataclass(frozen=True)
class Reading:
    reader: str
    kind: str       # IN, OUT, DOCKED or RELEASED
    vehicle: str
    event_id: str   # the same fact always has the same id: the yard ignores a repeated one


@dataclass
class Reader:
    id: str
    device: object
    offline: bool = False


def fact_id(*parts: str) -> str:
    return str(uuid.uuid5(NAMESPACE, "|".join(parts)))


def utc(at: datetime) -> str:
    return at.strftime("%Y-%m-%dT%H:%M:%S.") + f"{at.microsecond // 1000:03d}Z"


def parse(text: str) -> datetime:
    return datetime.fromisoformat(text.replace("Z", "+00:00"))


class YardSim:
    def __init__(self, seed: dict, connect):
        """connect(kind, id, topic, on_message) gives the MQTT client of a reader (READER) or display (DISPLAY)."""
        yard = seed["yard"]
        self.lock = threading.Lock()
        self.fleet = {v["code"]: v for v in yard["vehicles"]}
        self.types = {t["code"]: t for t in yard["vehicleTypes"]}
        self.gate = yard["gates"][0]["id"]
        self.reader_of = {d["code"]: d["readerId"] for d in seed["docks"]}
        self.readers = {i: Reader(i, connect("READER", i, None, None)) for i in [self.gate, *self.reader_of.values()]}
        self.display = connect("DISPLAY", "yard-board", BOARD_TOPIC, self.on_board)
        self.boards: dict[str, dict] = {}
        self.boards_at = float("-inf")
        self.queue: list[tuple[float, Reading]] = []   # arrivals still to happen
        self.on_the_way: dict[str, float] = {}         # arrived, but the display does not show it yet
        self.waiting_since: dict[str, float] = {}
        self.released_since: dict[str, float] = {}
        self.sent: dict[str, tuple[int, float]] = {}
        self.turn = 0

    # what the displays show -----------------------------------------------------------------------

    def on_board(self, topic: str, payload: bytes) -> None:
        try:
            board = json.loads(payload)
        except ValueError:
            return
        with self.lock:
            self.boards[topic.rsplit("/", 1)[1]] = board
            self.boards_at = time.monotonic()

    def responding(self, mono: float) -> bool:
        return "GATE" in self.boards and mono - self.boards_at < FRESH_S

    def _inside(self) -> set[str]:
        return set(self.boards.get("GATE", {}).get("inYard", []))

    # commands -------------------------------------------------------------------------------------

    def command(self, name: str, target: str | None) -> str:
        mono = time.monotonic()
        with self.lock:
            if name == "reader-offline":
                reader = self.readers.get(target or "")
                if reader is None:
                    raise ValueError(f"leitor desconhecido: {target}")
                reader.offline = True
                return f"leitor {reader.id} desligado"
            if self.readers[self.gate].offline:
                raise Conflict("o leitor da portaria está desligado: registre a chegada pela tela do pátio")
            if not self.responding(mono):
                raise Conflict("o pátio não está respondendo; tente de novo em alguns segundos")
            if name == "rush-hour":
                if target:
                    raise ValueError("rush-hour não recebe alvo")
                codes = [self._next(mono) for _ in range(RUSH_TRUCKS)]
                codes = [c for c in codes if c]
                if not codes:
                    raise Conflict("toda a frota simulada já está no pátio")
                for i, code in enumerate(codes):
                    self._enqueue(code, mono + i * RUSH_GAP_S)
                return f"hora de pico: {len(codes)} caminhões chegando ({', '.join(codes)})"
            if target and target not in self.fleet:
                raise ValueError(f"veículo desconhecido na frota simulada: {target}")
            if target and target not in self._outside(mono):
                raise Conflict(f"{target} já está no pátio")
            code = target or self._next(mono)
            if not code:
                raise Conflict("toda a frota simulada já está no pátio")
            self._enqueue(code, mono)
            kind = self.types[self.fleet[code]["type"]]
            return f"{code} chegando à portaria ({kind['name']}, {kind['capacityKg'] // 1000} t)"

    def normal(self) -> None:
        """Readers back, and nobody else on the way. The trucks already in the yard stay."""
        with self.lock:
            for r in self.readers.values():
                r.offline = False
            self.queue.clear()

    def _outside(self, mono: float) -> list[str]:
        self.on_the_way = {c: t for c, t in self.on_the_way.items() if mono - t < 15}
        busy = self._inside() | set(self.on_the_way) | {r.vehicle for _, r in self.queue}
        return [c for c in self.fleet if c not in busy]

    def _next(self, mono: float) -> str | None:
        """The fleet arrives in turns: a truck that just left does not come back first."""
        outside, codes = set(self._outside(mono)), list(self.fleet)
        for i in range(len(codes)):
            code = codes[(self.turn + i) % len(codes)]
            if code in outside:
                self.turn = (self.turn + i + 1) % len(codes)
                self.on_the_way[code] = mono
                return code
        return None

    def _enqueue(self, code: str, at: float) -> None:
        self.queue.append((at, Reading(self.gate, "IN", code, str(uuid.uuid4()))))
        self.on_the_way[code] = at

    def status(self) -> dict:
        mono = time.monotonic()
        with self.lock:
            return {
                "readers": [{"id": r.id, "offline": r.offline, "connected": r.device.connected} for r in self.readers.values()],
                "yard": {"responding": self.responding(mono), "fleet": len(self.fleet),
                         "inYard": len(self._inside() & set(self.fleet)), "arriving": len(self.queue)},
            }

    # what the readers see -------------------------------------------------------------------------

    def due(self, mono: float, now: datetime) -> list[Reading]:
        """Everything the readers should report by now. Pure on the displays' state: a restart loses nothing."""
        with self.lock:
            out = [r for at, r in self.queue if at <= mono]
            if self.responding(mono):
                out += self._moves(mono, now)
            return [r for r in out if not self.readers[r.reader].offline and self._may_send(r, mono)]

    def _moves(self, mono: float, now: datetime) -> list[Reading]:
        out, at_dock = [], set()
        for dock, reader in self.reader_of.items():
            b = self.boards.get(dock) or {}
            code, since = b.get("vehicleCode"), b.get("since")
            if code not in self.fleet or not since:
                continue
            at_dock.add(code)
            if b["status"] == "CALLED" and now >= parse(since) + timedelta(seconds=DRIVE_S):
                out.append(Reading(reader, "DOCKED", code, fact_id("DOCKED", dock, code, since)))
            elif b["status"] == "DOCKED" and b.get("expectedEndAt") and now >= parse(b["expectedEndAt"]):
                out.append(Reading(reader, "RELEASED", code, fact_id("RELEASED", dock, code, since)))
        gate = self.boards["GATE"]
        released = set(gate.get("released", [])) & set(self.fleet)
        waiting = (self._inside() & set(self.fleet)) - released - at_dock
        self.released_since = {c: self.released_since.get(c, mono) for c in released}
        self.waiting_since = {c: self.waiting_since.get(c, mono) for c in waiting}
        for since_of, limit in ((self.released_since, EXIT_S), (self.waiting_since, GIVE_UP_S)):
            for code, since in sorted(since_of.items()):
                if mono - since >= limit:
                    out.append(Reading(self.gate, "OUT", code, fact_id("OUT", code, str(since))))
        return out

    def _may_send(self, r: Reading, mono: float) -> bool:
        times, last = self.sent.get(r.event_id, (0, 0.0))
        return times == 0 or times < MAX_SENDS and mono - last >= RESEND_S

    def mark(self, r: Reading, mono: float) -> None:
        with self.lock:
            self.sent = {i: s for i, s in self.sent.items() if mono - s[1] < 600}
            self.sent[r.event_id] = (self.sent.get(r.event_id, (0, 0.0))[0] + 1, mono)
            if r.kind == "IN":
                self.queue = [(at, q) for at, q in self.queue if q.event_id != r.event_id]
                self.on_the_way[r.vehicle] = mono

    def message(self, r: Reading, now: datetime) -> tuple[str, dict]:
        base = {"eventId": r.event_id, "readAt": utc(now), "vehicleCode": r.vehicle}
        if r.kind in ("DOCKED", "RELEASED"):
            return f"torre/v1/docks/{r.reader}/presence", {**base, "readerId": r.reader, "event": r.kind}
        payload = {**base, "gateId": r.reader, "direction": r.kind}
        if r.kind == "IN":
            v = self.fleet[r.vehicle]
            payload["arrival"] = {
                "vehicleCode": v["code"], "vehicleType": v["type"], "capacityKg": self.types[v["type"]]["capacityKg"],
                "refrigerated": v["refrigerated"], "operation": v["operation"], "carrierCode": v["carrierCode"],
                "ownerId": v["ownerId"], "orderNumber": v["orderNumber"] or "",
            }
        return f"torre/v1/gates/{r.reader}/passage", payload

    # loop -----------------------------------------------------------------------------------------

    def loop(self, stop: threading.Event) -> None:
        self.display.start()
        while not stop.wait(0.5):
            try:
                self._round()
            except Exception:  # one display with something unexpected must not stop every truck
                log.exception("rodada dos caminhões simulados falhou")
        for device in [self.display, *(r.device for r in self.readers.values())]:
            device.stop()

    def _round(self) -> None:
        for reader in self.readers.values():
            if not reader.offline:
                reader.device.start()
            elif reader.device.stop():
                log.info("leitor %s parou de enviar", reader.id)
        now = datetime.now(timezone.utc)
        for r in self.due(time.monotonic(), now):
            topic, payload = self.message(r, now)
            if self.readers[r.reader].device.publish(topic, payload):
                self.mark(r, time.monotonic())
                log.info("leitor %s: %s %s", r.reader, r.vehicle, r.kind)

    def ready(self) -> bool:
        return self.display.connected and all(r.device.connected for r in self.readers.values() if not r.offline)
