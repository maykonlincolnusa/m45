"""The yard as its users see it: the gate and dock readers over MQTT, people through the API."""

from __future__ import annotations

import json
import os
import threading
import uuid
from datetime import datetime

import httpx
import paho.mqtt.client as mqtt

from helpers import ago, auth, env, password_var, publish_mqtt, utc, wait_until

YARD = os.environ.get("YARD_URL", "http://yard:8080")
GATE = "portaria-01"
CLEANUP = "Limpeza do teste de aceite (ambiente de demonstração)."


def get(path: str, user: str = "gestor.demo", **params) -> dict:
    r = httpx.get(f"{YARD}{path}", params=params, headers=auth(user), timeout=10)
    assert r.status_code == 200, f"GET {path}: {r.status_code} {r.text}"
    return r.json()


def post(path: str, body: dict, user: str = "operador.demo") -> httpx.Response:
    return httpx.post(f"{YARD}{path}", json=body, headers=auth(user), timeout=15)


def yard() -> dict:
    return get("/yard")


def in_yard(vehicle: str) -> dict | None:
    return next((v for v in yard()["visits"] if v["vehicleCode"] == vehicle), None)


def suggestion_for(vehicle: str) -> dict | None:
    return next((s for s in yard()["suggestions"] if s["vehicleCode"] == vehicle), None)


def real_seconds(yard_minutes: float) -> float:
    """How long that much yard time takes on the wall clock (the demo profile runs a faster clock)."""
    return yard_minutes * 60 / yard()["clockSpeed"]


def arrival(vehicle: str, **over) -> dict:
    return {"vehicleCode": vehicle, "vehicleType": "CARRETA", "capacityKg": 30000, "refrigerated": False,
            "operation": "UNLOAD", "carrierCode": "TRN-01", "ownerId": "DEP-ALFA", "orderNumber": "", **over}


def gate_message(direction: str, vehicle: str, at: datetime | None = None, event_id: str | None = None, **over) -> dict:
    m = {"gateId": GATE, "eventId": event_id or str(uuid.uuid4()), "readAt": utc(at or ago(0)), "direction": direction,
         "vehicleCode": vehicle}
    return {**m, "arrival": arrival(vehicle, **over)} if direction == "IN" else m


def at_gate(*messages: dict | bytes) -> None:
    publish_mqtt(GATE, password_var("READER", GATE), f"torre/v1/gates/{GATE}/passage", list(messages))


def at_dock(dock: str, event: str, vehicle: str, at: datetime | None = None) -> None:
    reader = dock.lower()
    publish_mqtt(reader, password_var("READER", reader), f"torre/v1/docks/{reader}/presence", [
        {"readerId": reader, "eventId": str(uuid.uuid4()), "readAt": utc(at or ago(0)), "event": event, "vehicleCode": vehicle}])


def arrive(vehicle: str, waited_minutes: float = 0, **over) -> dict:
    """The gate reader sees the truck; waited_minutes puts the arrival that much yard time in the past, as
    a reading that was held by the broker."""
    at_gate(gate_message("IN", vehicle, at=ago(real_seconds(waited_minutes)) if waited_minutes else None, **over))
    return wait_until(f"{vehicle} no pátio", lambda: in_yard(vehicle), timeout=10, every=0.3)


def wait_status(visit_id: str, status: str) -> dict:
    def current():
        v = get(f"/visits/{visit_id}")
        return v if v["visit"]["status"] == status else None
    return wait_until(f"permanência em {status}", current, timeout=10, every=0.3)


def empty_yard() -> None:
    """Every truck leaves and every dock is available: each test starts from the same yard."""
    for v in yard()["visits"]:
        r = post(f"/visits/{v['visitId']}/step", {"step": "DEPARTED", "justification": CLEANUP}, "gestor.demo")
        assert r.status_code in (200, 409), r.text
    for d in yard()["docks"]:
        if d["status"] == "BLOCKED":
            r = post(f"/docks/{d['code']}/status", {"status": "AVAILABLE", "justification": CLEANUP}, "gestor.demo")
            assert r.status_code == 200, r.text


class Boards:
    """What the displays of the yard show: the retained messages, read with the displays' credential."""

    def __init__(self):
        self.shown: dict[str, dict] = {}
        self.largest = 0
        self._ready = threading.Event()
        self.client = mqtt.Client(mqtt.CallbackAPIVersion.VERSION2, client_id=f"acceptance-{uuid.uuid4().hex[:12]}")
        self.client.username_pw_set("yard-board", env("MQTT_YARD_BOARD_PASSWORD"))
        self.client.on_connect = lambda c, *_: c.subscribe("torre/v1/yard/board/+", qos=1)
        self.client.on_message = self._message
        self.client.connect("mosquitto", 1883, keepalive=10)
        self.client.loop_start()

    def _message(self, client, userdata, m):
        self.largest = max(self.largest, len(m.payload))
        self.shown[m.topic.rsplit("/", 1)[1]] = json.loads(m.payload)

    def close(self) -> None:
        self.client.disconnect()
        self.client.loop_stop()
