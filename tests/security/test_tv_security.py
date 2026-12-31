"""TV mode (docs/decisoes/0020-modo-tv.md): a read-only wall display without login. What must hold:
- the snapshot carries only zones, temperatures, statuses and counters: no person, lot, order, position,
  sensor, truck, amount or identifier, checked against the real values in the services;
- it accepts no parameter, sets no cookie, is not cached and answers CORS only to the panel;
- the BFF's service account (profile viewer) reads five things and nothing else: no action, no audit trail,
  no inventory gRPC, no panel session."""

from __future__ import annotations

import base64
import json
import re
import sys
import uuid
from pathlib import Path

import httpx
import pytest

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "acceptance"))
from helpers import INVENTORY, ORDERS, TELEMETRY, auth, env, wait_until  # noqa: E402
from panel import BFF, WEB_ORIGIN  # noqa: E402
from test_security import AUDIT, KEYCLOAK, YARD, assert_no_leak, grpc_call, grpc_status  # noqa: E402
from alerts import ALERTS  # noqa: E402
from yard import arrive, empty_yard  # noqa: E402

pytestmark = pytest.mark.security

SNAPSHOT = f"{BFF}/tv/snapshot"
UUID = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}", re.I)
TOP_KEYS = {"at", "zones", "yard", "alerts", "totals", "listCap"}
YARD_KEYS = {"inYard", "waiting", "atRisk", "exceeded", "freeDocks", "docks"}
ALERT_KEYS = {"open", "critical", "unassigned"}
ZONE_KEYS = {"code", "name", "status", "temperatureC", "minC", "maxC", "excursion", "sensors", "quarantinedLots"}
TOTAL_KEYS = {"openExcursions", "quarantinedLots", "blockedOrders", "sensorsWithoutSignal"}


def viewer_token() -> str:
    r = httpx.post(f"{KEYCLOAK}/protocol/openid-connect/token", timeout=10, data={
        "grant_type": "client_credentials", "client_id": "torre-bff", "client_secret": env("OIDC_BFF_CLIENT_SECRET")})
    assert r.status_code == 200, r.text[:200]
    return r.json()["access_token"]


def claims(jwt: str) -> dict:
    part = jwt.split(".")[1]
    return json.loads(base64.urlsafe_b64decode(part + "=" * (-len(part) % 4)))


@pytest.fixture
def late_truck():
    """A truck of a known owner and carrier, with an amount running: the TV must count it and show nothing of it."""
    empty_yard()
    yield arrive("CAM-900601", waited_minutes=539, ownerId="DEP-GAMA", carrierCode="TRN-03")
    empty_yard()


def test_the_snapshot_carries_only_zones_temperatures_statuses_and_counters(late_truck):
    r = wait_until("o caminhão nos contadores do modo TV",
                   lambda: (a := httpx.get(SNAPSHOT, timeout=10)).status_code == 200 and (a.json()["yard"] or {}).get("exceeded") == 1 and a, 15, 0.5)
    snap = r.json()
    assert set(snap) == TOP_KEYS
    assert set(snap["totals"]) == TOTAL_KEYS and all(isinstance(v, int) and v >= 0 for v in snap["totals"].values())
    assert snap["zones"], "nenhuma zona no modo TV"
    for z in snap["zones"]:
        assert set(z) == ZONE_KEYS, z
        assert set(z["sensors"]) == {"ok", "noSignal"}
        assert z["excursion"] is None or set(z["excursion"]) == {"since", "peakC"}
    assert set(snap["yard"]) == YARD_KEYS and all(isinstance(v, int) and v >= 0 for v in snap["yard"].values()), snap["yard"]
    assert set(snap["alerts"]) == ALERT_KEYS and all(isinstance(v, int) and v >= 0 for v in snap["alerts"].values()), snap["alerts"]
    assert not UUID.search(r.text), "identificador no modo TV"
    assert "@" not in r.text and ".demo" not in r.text, "dado de pessoa no modo TV"
    # The real values that exist right now in the services must not appear in the snapshot.
    h = auth()
    secrets: set[str] = set()
    for b in httpx.get(f"{INVENTORY}/lots", headers=h, timeout=10).json()["balances"]:
        secrets |= {str(b.get(k)) for k in ("lotNumber", "positionCode", "ownerName", "productName", "productSku") if b.get(k)}
    for o in httpx.get(f"{ORDERS}/orders", headers=h, timeout=10).json()["orders"]:
        secrets |= {str(o.get(k)) for k in ("orderNumber", "city", "customerName") if o.get(k)}
    for z in httpx.get(f"{TELEMETRY}/zones", headers=h, timeout=10).json()["zones"]:
        secrets |= {s["sensorId"] for s in z["sensors"]}
        secrets.add(z["profile"]["name"])
    yard = httpx.get(f"{YARD}/yard", headers=h, timeout=10).json()
    for v in yard["visits"]:
        secrets |= {str(v[k]) for k in ("vehicleCode", "visitCode", "carrierName", "ownerName", "excessCents", "fromArrivalCents")}
    secrets |= {d["code"] for d in yard["docks"]}
    for o in httpx.get(f"{ALERTS}/board", headers=h, timeout=10).json()["occurrences"]:
        secrets |= {o["code"], o["kind"], str(o["assigneeName"] or o["code"])}
    assert late_truck["vehicleCode"] in secrets
    assert len(secrets) > 20, f"poucos valores reais para conferir: {len(secrets)}"
    leaked = sorted(s for s in secrets if len(s) >= 4 and s in r.text)
    assert not leaked, f"o modo TV mostrou: {leaked[:10]}"


def test_the_snapshot_refuses_parameters_other_methods_and_odd_paths():
    for url in (f"{SNAPSHOT}?zone=CF-01", f"{SNAPSHOT}?a", f"{SNAPSHOT}?status=OPEN&limit=500"):
        r = httpx.get(url, timeout=10)
        assert r.status_code == 400, (url, r.status_code)
        assert_no_leak(r, url)
    for method in ("POST", "PUT", "DELETE", "PATCH"):
        r = httpx.request(method, SNAPSHOT, json={"zone": "CF-01"}, headers={"origin": WEB_ORIGIN}, timeout=10)
        assert r.status_code in (400, 404, 405, 415), (method, r.status_code)
        assert_no_leak(r, f"{method} /tv/snapshot")
    for path in ("/tv", "/tv/", "/tv/snapshot/", "/tv/snapshot/../../api/zones", "/tv/snapshot%2f..%2fapi%2fzones", "/tv/zones",
                 "/tv/snapshot.json", "/TV/SNAPSHOT"):
        r = httpx.get(BFF + path, timeout=10)
        assert r.status_code in (400, 401, 404), (path, r.status_code)
        assert_no_leak(r, path)


def test_the_snapshot_sets_no_cookie_is_not_cached_and_cors_only_for_the_panel():
    r = httpx.get(SNAPSHOT, headers={"origin": WEB_ORIGIN}, timeout=10)
    assert r.status_code == 200
    assert "set-cookie" not in r.headers
    assert r.headers.get("cache-control") == "no-store"
    assert r.headers.get("access-control-allow-origin") == WEB_ORIGIN
    evil = httpx.get(SNAPSHOT, headers={"origin": "https://evil.example"}, timeout=10)
    assert "access-control-allow-origin" not in evil.headers
    for h in ("server", "x-powered-by"):
        assert h not in r.headers


def test_the_viewer_profile_belongs_only_to_the_bff_service_account():
    c = claims(viewer_token())
    assert "viewer" in c.get("roles", [])
    assert not set(c.get("roles", [])) & {"operator", "quality", "manager"}, c.get("roles")
    assert c.get("azp") == "torre-bff"
    for user in ("operador.demo", "qualidade.demo", "gestor.demo"):
        assert "viewer" not in claims(auth(user)["Authorization"].split()[1]).get("roles", []), user


def test_the_viewer_token_reads_five_things_and_nothing_else():
    h = {"Authorization": f"Bearer {viewer_token()}"}
    for url in (f"{TELEMETRY}/zones", f"{INVENTORY}/holds?status=OPEN", f"{ORDERS}/orders?status=BLOCKED", f"{YARD}/yard", f"{ALERTS}/board"):
        r = httpx.get(url, headers=h, timeout=10)
        assert r.status_code == 200, (url, r.status_code)
    some = str(uuid.uuid4())
    denied_reads = [
        f"{TELEMETRY}/zones/CF-01/readings", f"{TELEMETRY}/excursions", f"{TELEMETRY}/excursions/{some}", f"{TELEMETRY}/stats",
        f"{INVENTORY}/lots", f"{INVENTORY}/lots/{some}", f"{INVENTORY}/holds/{some}", f"{INVENTORY}/flags",
        f"{INVENTORY}/availability?ownerId={some}&sku=X&quantity=1", f"{ORDERS}/orders/{some}",
        f"{AUDIT}/timeline/{some}", f"{AUDIT}/entries", f"{AUDIT}/entries/1", f"{AUDIT}/verify",
        f"{YARD}/visits", f"{YARD}/visits/{some}", f"{YARD}/report",
        f"{ALERTS}/occurrences", f"{ALERTS}/occurrences/{some}", f"{ALERTS}/report",
    ]
    for url in denied_reads:
        r = httpx.get(url, headers=h, timeout=10)
        assert r.status_code == 403, f"o perfil viewer leu {url}: {r.status_code}"
        assert_no_leak(r, url)
    actions = [
        (f"{INVENTORY}/holds/{some}/decision", {"decision": "RELEASED", "justification": "Tentativa pelo modo TV."}),
        (f"{ORDERS}/orders", {"ownerId": some, "dock": "DOCA-01", "city": "Cidade", "lines": []}),
        (f"{ORDERS}/orders/{some}/cancel", {}),
        (f"{YARD}/visits/{some}/call", {"dockCode": "DOCA-01", "justification": ""}),
        (f"{YARD}/suggestions/{some}/decision", {"decision": "APPROVED", "justification": ""}),
        (f"{YARD}/docks/DOCA-01/status", {"status": "BLOCKED", "justification": "Tentativa pelo modo TV."}),
        (f"{ALERTS}/occurrences/{some}/acknowledge", {}),
        (f"{ALERTS}/occurrences/{some}/close", {"as": "DISMISSED", "justification": "Tentativa pelo modo TV."}),
    ]
    for url, body in actions:
        r = httpx.post(url, headers=h, json=body, timeout=10)
        assert r.status_code == 403, f"o perfil viewer agiu em {url}: {r.status_code}"
    r = grpc_call("ReserveStock", h["Authorization"].split()[1])
    assert r.status_code in (401, 403) or grpc_status(r) in ("16", "7"), f"gRPC aceitou o viewer: {r.status_code} {grpc_status(r)}"


def test_the_viewer_token_does_not_open_the_panel_api():
    """The panel API takes only its own session cookie: a bearer token, even a valid one, opens nothing."""
    h = {"Authorization": f"Bearer {viewer_token()}"}
    for path in ("/api/zones", "/api/holds", "/api/orders", "/api/audit/verify", "/api/events", "/auth/me"):
        r = httpx.get(BFF + path, headers=h, timeout=10)
        assert r.status_code == 401, (path, r.status_code)


def test_the_snapshot_has_a_request_limit():
    codes = [httpx.get(SNAPSHOT, timeout=10).status_code for _ in range(125)]
    assert 429 in codes, f"sem limite de requisições no modo TV: {sorted(set(codes))}"
    r = httpx.get(SNAPSHOT, timeout=10)
    assert r.status_code == 429
    assert_no_leak(r, "429 do modo TV")
