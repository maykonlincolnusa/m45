"""Infrastructure tests (Etapa 1): isolation and access rules are enforced by the services themselves."""

import base64
import json
import threading
import time
import uuid

import httpx
import paho.mqtt.client as mqtt
import psycopg
import pytest

from conftest import env

pytestmark = pytest.mark.infra

SERVICES = ["inventory", "orders", "telemetry", "yard", "alerts", "audit"]


# ---------------------------------------------------------------- PostgreSQL

def connect(user: str, password: str, db: str) -> psycopg.Connection:
    return psycopg.connect(host="postgres", port=5432, user=user, password=password, dbname=db,
                           connect_timeout=5, autocommit=True)


def app_password(svc: str) -> str:
    return env(f"PG_{svc.upper()}_APP_PASSWORD")


def owner_password(svc: str) -> str:
    return env(f"PG_{svc.upper()}_OWNER_PASSWORD")


@pytest.mark.parametrize("svc", SERVICES)
def test_each_service_reaches_only_its_own_database(svc):
    with connect(f"{svc}_app", app_password(svc), svc) as conn:
        assert conn.execute("select current_database()").fetchone()[0] == svc
    for other in SERVICES + ["keycloak", "postgres"]:
        if other == svc:
            continue
        with pytest.raises(psycopg.OperationalError, match="permission denied"):
            connect(f"{svc}_app", app_password(svc), other).close()


def test_timescaledb_only_in_the_telemetry_database():
    su = env("POSTGRES_SUPERUSER_PASSWORD")
    for db in SERVICES + ["keycloak", "postgres", "template1"]:
        with connect("postgres", su, db) as conn:
            exts = {r[0] for r in conn.execute("select extname from pg_extension")}
            assert ("timescaledb" in exts) == (db == "telemetry"), (db, exts)
    with connect("postgres", su, "telemetry") as conn:
        version, = conn.execute("select extversion from pg_extension where extname='timescaledb'").fetchone()
        license_, = conn.execute("show timescaledb.license").fetchone()
    assert version == "2.24.0"
    assert license_ == "apache"


def test_app_role_cannot_create_tables():
    with connect("inventory_app", app_password("inventory"), "inventory") as conn:
        with pytest.raises(psycopg.errors.InsufficientPrivilege):
            conn.execute("create table public.should_fail (id int)")


def test_audit_role_can_only_insert_and_select():
    table = f"probe_{uuid.uuid4().hex[:8]}"
    with connect("audit_owner", owner_password("audit"), "audit") as owner:
        owner.execute(f"create table public.{table} (id int primary key, v text)")
    try:
        with connect("audit_app", app_password("audit"), "audit") as app:
            app.execute(f"insert into public.{table} values (1, 'a')")
            assert app.execute(f"select v from public.{table}").fetchone()[0] == "a"
            with pytest.raises(psycopg.errors.InsufficientPrivilege):
                app.execute(f"update public.{table} set v = 'b'")
            with pytest.raises(psycopg.errors.InsufficientPrivilege):
                app.execute(f"delete from public.{table}")
            with pytest.raises(psycopg.errors.InsufficientPrivilege):
                app.execute(f"truncate public.{table}")
    finally:
        with connect("audit_owner", owner_password("audit"), "audit") as owner:
            owner.execute(f"drop table public.{table}")


def test_the_yard_service_cannot_rewrite_the_history():
    """Stays, steps, warnings and dated rules: the database refuses the change, whatever the service does."""
    with connect("yard_app", app_password("yard"), "yard") as app:
        for table in ("visits", "visit_steps", "dock_occupancies", "suggestions", "wait_alerts", "waiting_rules", "docks"):
            with pytest.raises(psycopg.errors.InsufficientPrivilege):
                app.execute(f"delete from {table}")
        for sql in ("update visit_steps set to_status = 'DEPARTED'", "update waiting_rules set cents_per_tonne_hour = 1",
                    "update wait_alerts set level = 'WARNING'", "truncate visit_steps"):
            with pytest.raises(psycopg.errors.InsufficientPrivilege):
                app.execute(sql)


def test_the_central_cannot_erase_an_occurrence_or_rewrite_its_steps():
    with connect("alerts_app", app_password("alerts"), "alerts") as app:
        for sql in ("delete from occurrences", "delete from occurrence_steps", "delete from installation",
                    "update occurrence_steps set by_name = 'outra pessoa'", "truncate occurrences"):
            with pytest.raises(psycopg.errors.InsufficientPrivilege):
                app.execute(sql)


# ---------------------------------------------------------------------- MQTT

class Mqtt:
    def __init__(self, username: str | None, password: str | None):
        self.connected = threading.Event()
        self.result = None
        self.messages: list[tuple[str, bytes]] = []
        self.client = mqtt.Client(mqtt.CallbackAPIVersion.VERSION2, client_id=f"test-{uuid.uuid4().hex[:8]}")
        if username:
            self.client.username_pw_set(username, password)
        self.client.on_connect = self._on_connect
        self.client.on_message = lambda c, u, m: self.messages.append((m.topic, m.payload))

    def _on_connect(self, client, userdata, flags, reason_code, properties):
        self.result = reason_code
        self.connected.set()

    def __enter__(self):
        self.client.connect("mosquitto", 1883, keepalive=10)
        self.client.loop_start()
        self.connected.wait(5)
        return self

    def __exit__(self, *exc):
        self.client.loop_stop()
        self.client.disconnect()

    @property
    def ok(self) -> bool:
        return self.result is not None and not self.result.is_failure


def sensor(sensor_id: str) -> Mqtt:
    return Mqtt(sensor_id, env(f"MQTT_SENSOR_{sensor_id.upper().replace('-', '_')}_PASSWORD"))


def topic(sensor_id: str) -> str:
    return f"torre/v1/sensors/{sensor_id}/reading"


def test_mqtt_anonymous_access_is_refused():
    with Mqtt(None, None) as anon:
        assert not anon.ok


def test_mqtt_wrong_password_is_refused():
    with Mqtt("cf01-s1", "wrong-password") as client:
        assert not client.ok


def test_sensor_can_publish_only_to_its_own_topic():
    with Mqtt("telemetry", env("MQTT_TELEMETRY_PASSWORD")) as sub, sensor("cf01-s1") as s1:
        assert sub.ok and s1.ok
        sub.client.subscribe("torre/v1/sensors/+/reading", qos=1)
        time.sleep(0.5)
        own = json.dumps({"probe": "own", "id": uuid.uuid4().hex}).encode()
        forged = json.dumps({"probe": "forged", "id": uuid.uuid4().hex}).encode()
        s1.client.publish(topic("cf01-s1"), own, qos=1).wait_for_publish(5)
        # A sensor pretending to be another one: the broker ACL drops it.
        s1.client.publish(topic("cf01-s2"), forged, qos=1).wait_for_publish(5)
        time.sleep(1.5)
    payloads = [p for _, p in sub.messages]
    assert own in payloads
    assert forged not in payloads


def test_telemetry_service_cannot_publish_sensor_readings():
    with Mqtt("telemetry", env("MQTT_TELEMETRY_PASSWORD")) as tel, \
         Mqtt("telemetry", env("MQTT_TELEMETRY_PASSWORD")) as sub:
        sub.client.subscribe("torre/v1/sensors/+/reading", qos=1)
        time.sleep(0.5)
        fake = json.dumps({"probe": "fake", "id": uuid.uuid4().hex}).encode()
        tel.client.publish(topic("cf01-s1"), fake, qos=1).wait_for_publish(5)
        time.sleep(1.5)
    assert fake not in [p for _, p in sub.messages]


def test_gate_and_dock_readers_publish_only_to_their_own_topic():
    def reader(device: str) -> Mqtt:
        return Mqtt(device, env(f"MQTT_READER_{device.upper().replace('-', '_')}_PASSWORD"))
    with Mqtt("yard", env("MQTT_YARD_PASSWORD")) as sub, reader("doca-01") as dock, reader("portaria-01") as gate:
        assert sub.ok and dock.ok and gate.ok
        sub.client.subscribe([("torre/v1/gates/+/passage", 1), ("torre/v1/docks/+/presence", 1)])
        time.sleep(0.5)
        sent = {}
        for name, client, where in (("own dock", dock, "docks/doca-01/presence"), ("other dock", dock, "docks/doca-02/presence"),
                                    ("gate by a dock", dock, "gates/portaria-01/passage"), ("own gate", gate, "gates/portaria-01/passage"),
                                    ("dock by a gate", gate, "docks/doca-01/presence")):
            sent[name] = json.dumps({"probe": name, "id": uuid.uuid4().hex}).encode()
            client.client.publish(f"torre/v1/{where}", sent[name], qos=1).wait_for_publish(5)
        time.sleep(1.5)
    received = {name for name, payload in sent.items() if payload in [p for _, p in sub.messages]}
    assert received == {"own dock", "own gate"}


def test_displays_of_the_yard_only_read():
    board = "torre/v1/yard/board/DOCA-01"
    with Mqtt("yard-board", env("MQTT_YARD_BOARD_PASSWORD")) as display, sensor("cf01-s1") as s1:
        assert display.ok and s1.ok
        for client in (display, s1):
            client.client.subscribe("torre/v1/yard/board/+", qos=1)
        deadline = time.monotonic() + 15  # the yard repeats the boards every 10 s
        while not display.messages and time.monotonic() < deadline:
            time.sleep(0.2)
        fake = json.dumps({"dockCode": "DOCA-01", "vehicleCode": "CAM-000", "status": "CALLED"}).encode()
        for client in (display, s1):
            client.client.publish(board, fake, qos=1).wait_for_publish(5)
        time.sleep(1.5)
    assert display.messages, "nenhum painel do pátio publicado"
    assert fake not in [p for _, p in display.messages]
    assert not s1.messages, "um sensor leu os painéis do pátio"


# ------------------------------------------------------------------ Keycloak

ISSUER = "http://localhost:8180/realms/torre"
INTERNAL = "http://keycloak:8080/realms/torre"


def jwt_claims(token: str) -> dict:
    payload = token.split(".")[1]
    return json.loads(base64.urlsafe_b64decode(payload + "=" * (-len(payload) % 4)))


def password_grant(client_id: str, secret: str, username: str, password: str) -> httpx.Response:
    return httpx.post(f"{INTERNAL}/protocol/openid-connect/token", timeout=10, data={
        "grant_type": "password", "client_id": client_id, "client_secret": secret,
        "username": username, "password": password, "scope": "openid",
    })


def test_oidc_discovery_uses_the_public_issuer():
    doc = httpx.get(f"{INTERNAL}/.well-known/openid-configuration", timeout=10).json()
    assert doc["issuer"] == ISSUER
    assert "S256" in doc["code_challenge_methods_supported"]


@pytest.mark.parametrize("username,password_var,role", [
    ("operador.demo", "DEMO_OPERATOR_PASSWORD", "operator"),
    ("qualidade.demo", "DEMO_QUALITY_PASSWORD", "quality"),
    ("gestor.demo", "DEMO_MANAGER_PASSWORD", "manager"),
])
def test_demo_users_get_exactly_their_role(username, password_var, role):
    resp = password_grant("torre-tests", env("OIDC_TESTS_CLIENT_SECRET"), username, env(password_var))
    assert resp.status_code == 200, resp.text
    claims = jwt_claims(resp.json()["access_token"])
    assert claims["iss"] == ISSUER
    aud = claims["aud"] if isinstance(claims["aud"], list) else [claims["aud"]]
    assert "torre-bff" in aud
    business_roles = set(claims["roles"]) & {"operator", "quality", "manager"}
    assert business_roles == {role}


def test_wrong_password_gets_no_token():
    resp = password_grant("torre-tests", env("OIDC_TESTS_CLIENT_SECRET"), "operador.demo", "wrong-password")
    # RFC 6749 section 5.2: invalid credentials are 400 with error=invalid_grant.
    assert resp.status_code == 400
    assert resp.json()["error"] == "invalid_grant"
    assert "access_token" not in resp.json()


def test_bff_client_does_not_allow_password_grant():
    resp = password_grant("torre-bff", env("OIDC_BFF_CLIENT_SECRET"), "operador.demo", env("DEMO_OPERATOR_PASSWORD"))
    assert resp.status_code in (400, 401)
    assert resp.json().get("error") in ("unauthorized_client", "invalid_client")
