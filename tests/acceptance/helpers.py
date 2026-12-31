"""Shared helpers for the acceptance tests. They talk to the running stack over the backend network:
simulator control API, internal service APIs, MQTT (as a sensor), Kafka and PostgreSQL."""

from __future__ import annotations

import json
import os
import time
import uuid
from datetime import datetime, timedelta, timezone
from pathlib import Path
from typing import Callable

import httpx
import paho.mqtt.client as mqtt
import psycopg
import pytest
from jsonschema import Draft202012Validator
from kafka import KafkaConsumer, TopicPartition
from referencing import Registry, Resource

CONTRACTS = Path(os.environ.get("CONTRACTS_DIR", "/work/contracts"))
TELEMETRY = os.environ.get("TELEMETRY_URL", "http://telemetry:8080")
SIMULATOR = os.environ.get("SIMULATOR_URL", "http://simulator:8090")
KAFKA = os.environ.get("KAFKA_BROKERS", "redpanda:9092")
CONTRACT_BASE = "https://torre.example/contracts/events/"


def env(name: str) -> str:
    value = os.environ.get(name)
    if not value:
        pytest.fail(f"variável de ambiente {name} ausente (o contêiner de testes lê o .env)")
    return value


def log(msg: str) -> None:
    print(f"[{datetime.now().strftime('%H:%M:%S')}] {msg}", flush=True)


def utc(dt: datetime) -> str:
    return dt.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.") + f"{dt.microsecond // 1000:03d}Z"


def parse_ts(s: str) -> datetime:
    return datetime.fromisoformat(s.replace("Z", "+00:00"))


def wait_until(what: str, fn: Callable[[], object], timeout: float, every: float = 1.0):
    """Polls fn until it returns a truthy value; fails with a clear message after timeout."""
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        last = fn()
        if last:
            return last
        time.sleep(every)
    pytest.fail(f"tempo esgotado ({timeout:.0f} s) esperando: {what}; último valor: {last!r}")


# ------------------------------------------------------------------ simulator

def sim(command: str, target: str | None = None) -> dict:
    r = httpx.post(f"{SIMULATOR}/commands", json={"command": command, "target": target},
                   headers={"X-Simulator-Secret": env("SIMULATOR_CONTROL_SECRET")}, timeout=5)
    assert r.status_code == 200, r.text
    log(f"simulador: {command} {target or ''} -> {r.json()['message']}")
    return r.json()


# ------------------------------------------------------------------ telemetry API

def zones() -> dict[str, dict]:
    r = httpx.get(f"{TELEMETRY}/zones", headers=auth(), timeout=5)
    r.raise_for_status()
    return {z["code"]: z for z in r.json()["zones"]}


def zone(code: str) -> dict:
    return zones()[code]


def excursions(zone_code: str, status: str | None = None) -> list[dict]:
    params = {"zone": zone_code, "limit": 500}
    if status:
        params["status"] = status
    r = httpx.get(f"{TELEMETRY}/excursions", params=params, headers=auth(), timeout=5)
    r.raise_for_status()
    return r.json()["excursions"]


def stats() -> dict:
    return httpx.get(f"{TELEMETRY}/stats", headers=auth(), timeout=5).json()["sinceStart"]


def make_zone_quiet(code: str, timeout: float = 180) -> None:
    """Puts the warehouse back to normal and waits until the zone has no open excursion and is NORMAL."""
    sim("normal")
    wait_until(f"{code} sem excursão aberta e NORMAL",
               lambda: not excursions(code, "OPEN") and zone(code)["status"] == "NORMAL", timeout, every=2)


# ------------------------------------------------------------------ MQTT, as a device

def publish_mqtt(user: str, password_var: str, topic: str, payloads: list[dict | bytes]) -> None:
    """Publishes with the device's own credential (QoS 1) and waits for the broker to acknowledge."""
    client = mqtt.Client(mqtt.CallbackAPIVersion.VERSION2, client_id=f"acceptance-{uuid.uuid4().hex[:12]}",
                         protocol=mqtt.MQTTv311)
    client.username_pw_set(user, env(password_var))
    client.connect("mosquitto", 1883, keepalive=10)
    client.loop_start()
    try:
        for p in payloads:
            info = client.publish(topic, p if isinstance(p, bytes) else json.dumps(p), qos=1)
            info.wait_for_publish(timeout=5)
            assert info.is_published(), "o broker não confirmou a publicação"
    finally:
        client.disconnect()
        client.loop_stop()


def password_var(kind: str, device: str) -> str:
    return f"MQTT_{kind}_{device.upper().replace('-', '_')}_PASSWORD"


def publish_as_sensor(sensor_id: str, payloads: list[dict | bytes], topic_sensor: str | None = None) -> None:
    publish_mqtt(sensor_id, password_var("SENSOR", sensor_id), f"torre/v1/sensors/{topic_sensor or sensor_id}/reading", payloads)


def reading(sensor_id: str, at: datetime, celsius: float, seq: int) -> dict:
    return {"sensorId": sensor_id, "sensorTime": utc(at), "celsius": celsius, "seq": seq}


# ------------------------------------------------------------------ PostgreSQL (telemetry, read-only use)

def telemetry_db() -> psycopg.Connection:
    return psycopg.connect(host="postgres", user="telemetry_app", password=env("PG_TELEMETRY_APP_PASSWORD"),
                           dbname="telemetry", connect_timeout=5, autocommit=True)


# ------------------------------------------------------------------ Kafka

class EventWatch:
    """Reads a topic from the current end onwards (started BEFORE the action under test)."""

    def __init__(self, topic: str):
        self.topic = topic
        self.consumer = KafkaConsumer(bootstrap_servers=KAFKA, group_id=None, enable_auto_commit=False,
                                      client_id="torre-acceptance", request_timeout_ms=20000)
        deadline = time.monotonic() + 20
        parts = None
        while not parts and time.monotonic() < deadline:
            self.consumer.topics()
            parts = self.consumer.partitions_for_topic(topic)
        assert parts, f"tópico {topic} sem partições visíveis"
        self.consumer.assign([TopicPartition(topic, p) for p in sorted(parts)])
        self.consumer.seek_to_end()
        for tp in self.consumer.assignment():
            self.consumer.position(tp)  # resolve the end offset now, not lazily after the action
        self.records: list = []

    def wait_for(self, what: str, predicate: Callable[[dict], bool], timeout: float = 60):
        deadline = time.monotonic() + timeout
        while True:
            for rec in self.records:
                if predicate(rec["value"]):
                    return rec
            if time.monotonic() > deadline:
                pytest.fail(f"evento não chegou em {timeout:.0f} s: {what} ({len(self.records)} lidos)")
            for batch in self.consumer.poll(timeout_ms=1000).values():
                for msg in batch:
                    self.records.append({"key": msg.key.decode() if msg.key else None,
                                         "partition": msg.partition, "value": json.loads(msg.value)})

    def close(self):
        self.consumer.close()


# ------------------------------------------------------------------ contracts

_registry: Registry | None = None
_catalog: dict | None = None


def _load():
    global _registry, _catalog
    if _registry is None:
        resources = []
        for f in sorted((CONTRACTS / "events").glob("*.schema.json")):
            doc = json.loads(f.read_text(encoding="utf-8"))
            resources.append((doc["$id"], Resource.from_contents(doc)))
        _registry = Registry().with_resources(resources)
        _catalog = json.loads((CONTRACTS / "events" / "catalog.v1.json").read_text(encoding="utf-8"))
    return _registry, _catalog


def assert_matches_contract(envelope: dict, key: str | None = None) -> None:
    registry, catalog = _load()
    entry = next((t for t in catalog["types"] if t["type"] == envelope.get("type")), None)
    assert entry, f"tipo fora do catálogo: {envelope.get('type')}"
    env_validator = Draft202012Validator({"$ref": CONTRACT_BASE + "envelope.v1.schema.json"}, registry=registry)
    errors = [e.message for e in env_validator.iter_errors(envelope)]
    assert not errors, f"envelope inválido: {errors}"
    data_validator = Draft202012Validator({"$ref": CONTRACT_BASE + entry["schema"]}, registry=registry)
    errors = [e.message for e in data_validator.iter_errors(envelope["data"])]
    assert not errors, f"{entry['type']}: data inválido: {errors}"
    value = envelope["data"]
    for part in entry["subjectField"].split("."):  # "target.id" is a nested field
        value = value[part]
    assert envelope["subject"] == value
    if key is not None:
        assert key == envelope["subject"], "a chave de partição precisa ser o subject"


def ago(seconds: float) -> datetime:
    """UTC instant truncated to milliseconds: the precision readings are sent and stored with."""
    at = datetime.now(timezone.utc) - timedelta(seconds=seconds)
    return at.replace(microsecond=at.microsecond // 1000 * 1000)


# ------------------------------------------------------------------ OIDC (demo users) and inventory API

INVENTORY = os.environ.get("INVENTORY_URL", "http://inventory:8080")
KEYCLOAK_TOKEN_URL = "http://keycloak:8080/realms/torre/protocol/openid-connect/token"
DEMO_USERS = {"operador.demo": "DEMO_OPERATOR_PASSWORD", "qualidade.demo": "DEMO_QUALITY_PASSWORD",
              "gestor.demo": "DEMO_MANAGER_PASSWORD"}
_tokens: dict[str, tuple[float, str]] = {}


def token(username: str) -> str:
    """Access token of a demo user (password grant of the test-only client of the demo realm)."""
    # Wall clock, as the token's exp: a monotonic clock stops while the machine sleeps, and a token that looks
    # fresh to it may already be expired for the services.
    cached = _tokens.get(username)
    if cached and cached[0] > time.time():
        return cached[1]
    r = httpx.post(KEYCLOAK_TOKEN_URL, timeout=10, data={
        "grant_type": "password", "client_id": "torre-tests", "client_secret": env("OIDC_TESTS_CLIENT_SECRET"),
        "username": username, "password": env(DEMO_USERS[username]), "scope": "openid"})
    assert r.status_code == 200, r.text
    body = r.json()
    _tokens[username] = (time.time() + body["expires_in"] - 30, body["access_token"])
    return body["access_token"]


def auth(user: str = "gestor.demo") -> dict[str, str]:
    """Every internal route requires a user token issued to the panel (docs/decisoes/0015)."""
    return {"Authorization": f"Bearer {token(user)}"}


def inv(path: str, **params) -> dict:
    r = httpx.get(f"{INVENTORY}{path}", params={k: v for k, v in params.items() if v is not None}, headers=auth(), timeout=10)
    assert r.status_code == 200, f"GET {path}: {r.status_code} {r.text}"
    return r.json()


def holds(zone: str | None = None, status: str | None = None, excursion_id: str | None = None) -> list[dict]:
    return inv("/holds", zone=zone, status=status, excursionId=excursion_id)["holds"]


def balances(zone: str | None = None) -> list[dict]:
    return inv("/lots", zone=zone)["balances"]


def decide(hold_id: str, decision: str | None, justification: str | None, user: str | None = "qualidade.demo") -> httpx.Response:
    headers = {"Authorization": f"Bearer {token(user)}"} if user else {}
    return httpx.post(f"{INVENTORY}/holds/{hold_id}/decision", headers=headers, timeout=10,
                      json={"decision": decision, "justification": justification})


def release_open_holds(reason: str = "Liberação de limpeza do teste de aceite (ambiente de demonstração).") -> int:
    """Leaves no OPEN quarantine behind, so each test starts from available stock."""
    count = 0
    for h in holds(status="OPEN"):
        r = decide(h["holdId"], "RELEASED", reason)
        assert r.status_code in (200, 409), r.text
        count += r.status_code == 200
    if count:
        log(f"{count} quarentena(s) abertas liberadas na limpeza")
    return count


def produce(topic: str, key: str, value: bytes, times: int = 1) -> None:
    """Publishes raw bytes as another service would (no compression, acks=all)."""
    from kafka import KafkaProducer
    producer = KafkaProducer(bootstrap_servers=KAFKA, acks="all", client_id="torre-acceptance")
    try:
        for _ in range(times):
            producer.send(topic, key=key.encode(), value=value).get(timeout=20)
    finally:
        producer.close()


# ------------------------------------------------------------------ orders API

ORDERS = os.environ.get("ORDERS_URL", "http://orders:8080")


def orders_get(path: str, **params) -> dict:
    r = httpx.get(f"{ORDERS}{path}", params={k: v for k, v in params.items() if v is not None}, headers=auth(), timeout=10)
    assert r.status_code == 200, f"GET {path}: {r.status_code} {r.text}"
    return r.json()


def order(order_id: str) -> dict:
    return orders_get(f"/orders/{order_id}")


def create_order(owner: str, sku: str, quantity: int, dock: str = "DOCA-01", user: str | None = "operador.demo") -> httpx.Response:
    headers = {"Authorization": f"Bearer {token(user)}"} if user else {}
    return httpx.post(f"{ORDERS}/orders", headers=headers, timeout=20, json={
        "ownerId": owner, "dockCode": dock,
        "destination": {"city": "Cidade Fictícia", "state": "RJ", "ibgeCode": 3304557},
        "lines": [{"productSku": sku, "quantity": quantity}]})


def act(order_id: str, action: str, user: str | None = "operador.demo") -> httpx.Response:
    headers = {"Authorization": f"Bearer {token(user)}"} if user else {}
    return httpx.post(f"{ORDERS}/orders/{order_id}/{action}", headers=headers, timeout=20)


def new_ready_order(owner: str, sku: str, quantity: int = 1) -> dict:
    """Creates an order (reserved inline by FEFO) and takes it to READY. Returns the order detail."""
    r = create_order(owner, sku, quantity)
    assert r.status_code == 201, r.text
    detail = r.json()
    oid = detail["order"]["orderId"]
    assert detail["order"]["status"] == "RESERVED", detail["order"]
    for action in ("pick", "ready"):
        r = act(oid, action)
        assert r.status_code == 200, f"{action}: {r.status_code} {r.text}"
    detail = order(oid)
    assert detail["order"]["status"] == "READY"
    return detail


def lot_movements(lot_id: str) -> list[dict]:
    return inv(f"/lots/{lot_id}")["movements"]


def flags() -> list[dict]:
    return inv("/flags")["flags"]


def release_holds_of(excursion_id: str, reason: str = "Liberação de limpeza do teste de aceite (ambiente de demonstração).") -> None:
    for h in holds(excursion_id=excursion_id, status="OPEN"):
        r = decide(h["holdId"], "RELEASED", reason)
        assert r.status_code in (200, 409), r.text


def excursion_opened_event(zone_code: str, first_out_of_range: datetime | None = None) -> dict:
    """An excursion.opened as the telemetry would publish it (injected by the test)."""
    exc_id = str(uuid.uuid4())
    at = ago(0)
    return {
        "specversion": "1.0", "id": str(uuid.uuid4()), "type": "torre.telemetry.excursion.opened.v1",
        "source": "/torre/telemetry", "time": utc(at), "subject": zone_code, "correlationid": exc_id,
        "datacontenttype": "application/json",
        "data": {"excursionId": exc_id, "zoneCode": zone_code,
                 "profile": {"name": "demo", "minC": 15, "maxC": 30, "maxOutOfRangeSeconds": 60},
                 "firstOutOfRangeAt": utc(first_out_of_range or ago(61)), "openedAt": utc(at), "peakC": 31.5,
                 "sensorIds": [f"{zone_code.lower().replace('-', '')}-s1"]},
    }


def inject_excursion(zone_code: str, **kw) -> str:
    ev = excursion_opened_event(zone_code, **kw)
    assert_matches_contract(ev, zone_code)
    produce("telemetry.events.v1", zone_code, json.dumps(ev).encode())
    return ev["data"]["excursionId"]
