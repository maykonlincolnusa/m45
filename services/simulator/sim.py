"""Simulated sensors, trucks and readers of the fictitious TORRE site.

Everything here is simulated, and nothing here leaves the internal network. Each sensor and each reader is its
own MQTT client with its own credential.

Commands (HTTP control API on the internal network, header X-Simulator-Secret):
  normal | cooling-failure <zone> | sensor-offline <sensor> | sensor-drift <sensor> | door-open <zone>
  truck-arrival [vehicle] | rush-hour | reader-offline <reader>
"""

from __future__ import annotations

import hmac
import json
import logging
import math
import os
import random
import signal
import threading
import time
from dataclasses import dataclass, field
from datetime import datetime, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import yard_sim
from device import Device, password_key

log = logging.getLogger("simulator")

# --- physics (pure, unit-tested in test_physics.py) -------------------------------------------

STEP_SECONDS = 0.5
COLD_FAILURE_TARGET_C = 12.0   # a cold room without cooling drifts up to about 12 °C in the demo
COLD_TAU_S = 20.0              # cold room time constant (fast, so the demo fits in minutes)
DRY_TAU_S = 40.0
DOOR_PEAK_OFFSET_C = 5.5       # door open: air near the sensors warms up quickly...
DOOR_RISE_TAU_S = 1.5
DOOR_FALL_TAU_S = 4.0          # ...and the cooling unit pulls it back down after closing
DOOR_OPEN_SECONDS = 10.0       # short spike, well below the 30 s of the demo profile
DRIFT_C = 2.5                  # sensor-drift: miscalibrated sensor reads +2.5 °C
NOISE_SD_C = 0.05
OUTSIDE_C = 27.0               # fixed ambient temperature around the simulated warehouse


@dataclass
class ZoneState:
    code: str
    cold: bool
    nominal_c: float
    temp_c: float
    cooling_failed: bool = False
    door_until: float = 0.0
    door_offset_c: float = 0.0

    def target(self, outside_c: float) -> float:
        if self.cold:
            if self.cooling_failed:
                return COLD_FAILURE_TARGET_C
            return self.nominal_c + 0.03 * (outside_c - 25.0)
        # Dry area: follows the outside temperature; an HVAC failure lets it reach the outside.
        if self.cooling_failed:
            return outside_c
        return self.nominal_c + 0.3 * (outside_c - 25.0)

    def step(self, now: float, dt: float, outside_c: float) -> None:
        tau = COLD_TAU_S if self.cold else DRY_TAU_S
        self.temp_c += (self.target(outside_c) - self.temp_c) * (1 - math.exp(-dt / tau))
        if now < self.door_until:
            self.door_offset_c += (DOOR_PEAK_OFFSET_C - self.door_offset_c) * (1 - math.exp(-dt / DOOR_RISE_TAU_S))
        else:
            self.door_offset_c += (0.0 - self.door_offset_c) * (1 - math.exp(-dt / DOOR_FALL_TAU_S))

    @property
    def air_c(self) -> float:
        return self.temp_c + self.door_offset_c


@dataclass
class SensorState:
    id: str
    zone: str
    bias_c: float
    device: Device = field(repr=False)
    offline: bool = False
    drift_c: float = 0.0
    seq: int = 0


def utc_now() -> str:
    now = datetime.now(timezone.utc)
    return now.strftime("%Y-%m-%dT%H:%M:%S.") + f"{now.microsecond // 1000:03d}Z"


# --- simulator ---------------------------------------------------------------------------------

COMMANDS = {"normal", "cooling-failure", "sensor-offline", "sensor-drift", "door-open"}


class Simulator:
    def __init__(self, seed: dict, env: dict[str, str]):
        self.env = env
        self.lock = threading.Lock()
        self.stop = threading.Event()
        self.zones: dict[str, ZoneState] = {}
        for z in seed["zones"]:
            cold = z["storageCondition"].startswith("REFRIGERATED")
            zs = ZoneState(code=z["code"], cold=cold, nominal_c=float(z["nominalC"]), temp_c=0.0)
            zs.temp_c = zs.target(OUTSIDE_C)
            self.zones[z["code"]] = zs
        self.sensors: dict[str, SensorState] = {}
        for i, s in enumerate(sorted(seed["sensors"], key=lambda s: s["id"])):
            bias = 0.0 if s["id"].endswith("-s1") else 0.08
            self.sensors[s["id"]] = SensorState(id=s["id"], zone=s["zoneCode"], bias_c=bias,
                                                device=self.connect("SENSOR", s["id"], None, None))
        self.yard = yard_sim.YardSim(seed, self.connect)
        self.last_tick = time.monotonic()

    def connect(self, kind: str, device_id: str, topic, on_message) -> Device:
        key = "MQTT_YARD_BOARD_PASSWORD" if kind == "DISPLAY" else password_key(kind, device_id)
        return Device(self.env, device_id, self.env[key], topic, on_message)

    # commands ---------------------------------------------------------------------------------

    def command(self, name: str, target: str | None) -> str:
        if name in yard_sim.COMMANDS:
            return self.yard.command(name, target)
        if name not in COMMANDS:
            raise ValueError(f"comando desconhecido: {name}")
        with self.lock:
            if name == "normal":
                if target:
                    raise ValueError("normal não recebe alvo")
                self.yard.normal()
                for z in self.zones.values():
                    z.cooling_failed, z.door_until = False, 0.0
                for s in self.sensors.values():
                    s.offline, s.drift_c = False, 0.0
                return "galpão de volta ao normal"
            if name in ("cooling-failure", "door-open"):
                zone = self.zones.get(target or "")
                if zone is None:
                    raise ValueError(f"zona desconhecida: {target}")
                if name == "cooling-failure":
                    zone.cooling_failed = True
                    return f"falha de refrigeração em {zone.code}"
                zone.door_until = time.monotonic() + DOOR_OPEN_SECONDS
                return f"porta aberta em {zone.code} por {DOOR_OPEN_SECONDS:.0f} s"
            sensor = self.sensors.get(target or "")
            if sensor is None:
                raise ValueError(f"sensor desconhecido: {target}")
            if name == "sensor-offline":
                sensor.offline = True
                return f"sensor {sensor.id} desligado"
            sensor.drift_c = DRIFT_C
            return f"sensor {sensor.id} descalibrado (+{DRIFT_C} °C)"

    def status(self) -> dict:
        with self.lock:
            return {
                "notice": "Galpão, sensores, caminhões e leitores simulados.",
                "zones": [{
                    "code": z.code, "airC": round(z.air_c, 2), "coolingFailed": z.cooling_failed,
                    "doorOpen": time.monotonic() < z.door_until,
                } for z in self.zones.values()],
                "sensors": [{
                    "id": s.id, "zone": s.zone, "offline": s.offline, "driftC": s.drift_c,
                    "connected": s.device.connected, "seq": s.seq,
                } for s in self.sensors.values()],
                **self.yard.status(),
            }

    # loops ------------------------------------------------------------------------------------

    def physics_loop(self) -> None:
        last = time.monotonic()
        while not self.stop.wait(STEP_SECONDS):
            now = time.monotonic()
            with self.lock:
                for z in self.zones.values():
                    z.step(now, now - last, OUTSIDE_C)
            last = self.last_tick = now

    def sensor_loop(self, sensor: SensorState, offset_s: float) -> None:
        interval = float(self.env.get("SENSOR_INTERVAL_SECONDS", "2"))
        rng = random.Random(sensor.id)
        if self.stop.wait(offset_s):
            return
        while not self.stop.is_set():
            with self.lock:
                offline = sensor.offline
            if offline:
                if sensor.device.stop():
                    log.info("sensor %s parou de enviar", sensor.id)
            else:
                sensor.device.start()
                with self.lock:
                    zone = self.zones[sensor.zone]
                    value = zone.air_c + sensor.bias_c + sensor.drift_c + rng.gauss(0, NOISE_SD_C)
                    sensor.seq += 1
                    payload = {"sensorId": sensor.id, "sensorTime": utc_now(),
                               "celsius": round(value, 2), "seq": sensor.seq}
                sensor.device.publish(f"torre/v1/sensors/{sensor.id}/reading", payload)
            if self.stop.wait(interval):
                break
        sensor.device.stop()

    def ready(self) -> bool:
        if time.monotonic() - self.last_tick > 5:
            return False
        with self.lock:
            return self.yard.ready() and all(s.device.connected for s in self.sensors.values() if not s.offline)


# --- control API -------------------------------------------------------------------------------

def make_handler(sim: Simulator, secret: str):
    class Handler(BaseHTTPRequestHandler):
        server_version = "torre-simulator"
        sys_version = ""

        def send_response(self, code, message=None):  # no Server header: nothing about the software leaks
            self.log_request(code)
            self.send_response_only(code, message)
            self.send_header("Date", self.date_time_string())

        def log_message(self, fmt, *args):  # quiet access log
            pass

        def _json(self, status: int, body: dict) -> None:
            raw = json.dumps(body, ensure_ascii=False).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(raw)))
            self.send_header("Cache-Control", "no-store")
            self.end_headers()
            self.wfile.write(raw)

        def _authorized(self) -> bool:
            given = self.headers.get("X-Simulator-Secret", "")
            if hmac.compare_digest(given.encode(), secret.encode()):
                return True
            self._json(401, {"error": "segredo do simulador ausente ou inválido"})
            return False

        def do_GET(self):
            if self.path == "/health/live":
                return self._json(200, {"status": "UP"})
            if self.path == "/health/ready":
                ok = sim.ready()
                return self._json(200 if ok else 503, {"status": "UP" if ok else "DOWN"})
            if self.path == "/status":
                if self._authorized():
                    self._json(200, sim.status())
                return
            self._json(404, {"error": "não encontrado"})

        def do_POST(self):
            if self.path != "/commands":
                return self._json(404, {"error": "não encontrado"})
            if not self._authorized():
                return
            try:
                length = int(self.headers.get("Content-Length", "0"))
            except ValueError:
                length = -1
            if not 0 < length <= 1024:
                return self._json(400, {"error": "corpo JSON de até 1 KB"})
            try:
                body = json.loads(self.rfile.read(length))
                if not isinstance(body, dict) or set(body) - {"command", "target"}:
                    raise ValueError("campos aceitos: command, target")
                name, target = body.get("command"), body.get("target")
                if not isinstance(name, str) or (target is not None and not isinstance(target, str)):
                    raise ValueError("command e target devem ser texto")
                message = sim.command(name, target)
            except yard_sim.Conflict as exc:
                return self._json(409, {"error": str(exc)})
            except (ValueError, json.JSONDecodeError) as exc:
                return self._json(400, {"error": str(exc)})
            log.info("comando: %s %s -> %s", name, target or "", message)
            self._json(200, {"ok": True, "message": message, "at": utc_now()})

    return Handler


def main() -> None:
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s %(message)s")
    env = dict(os.environ)
    secret = env.get("SIMULATOR_CONTROL_SECRET", "")
    if len(secret) < 16:
        raise SystemExit("SIMULATOR_CONTROL_SECRET ausente ou curto demais (mínimo 16 caracteres)")
    with open(env.get("SEED_PATH", "/seed/warehouse.json"), encoding="utf-8") as f:
        seed = json.load(f)
    sim = Simulator(seed, env)

    threads = [threading.Thread(target=sim.physics_loop, name="physics", daemon=True),
               threading.Thread(target=sim.yard.loop, args=(sim.stop,), name="yard", daemon=True)]
    interval = float(env.get("SENSOR_INTERVAL_SECONDS", "2"))
    for i, s in enumerate(sim.sensors.values()):
        # Stagger: the two sensors of a zone report at different instants.
        offset = (i % 2) * interval / 2
        threads.append(threading.Thread(target=sim.sensor_loop, args=(s, offset), name=s.id, daemon=True))
    for t in threads:
        t.start()

    server = ThreadingHTTPServer(("0.0.0.0", int(env.get("CONTROL_PORT", "8090"))), make_handler(sim, secret))
    server.timeout = 1

    def shutdown(signum, frame):
        log.info("sinal %s: encerrando", signum)
        sim.stop.set()

    signal.signal(signal.SIGTERM, shutdown)
    signal.signal(signal.SIGINT, shutdown)
    log.info("simulador no ar: %d zonas, %d sensores, %d leitores e %d caminhões (dados simulados)",
             len(sim.zones), len(sim.sensors), len(sim.yard.readers), len(sim.yard.fleet))
    while not sim.stop.is_set():
        server.handle_request()
    server.server_close()
    for t in threads:
        t.join(timeout=3)
    log.info("encerrado")


if __name__ == "__main__":
    main()
