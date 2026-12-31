"""Acceptance tests of the panel API (bff), against the running stack, as a browser uses it: real login at
Keycloak (authorization code + PKCE), session cookie, actions, live events.

Spec items covered: the profile is checked on the server, not only hidden on the screen (7 and 8 through
the panel); every human action, allowed or not, reaches the audit trail with who, what and target; live
events by SSE, with reconnection from the last event received."""

import uuid

import httpx
import pytest

from helpers import EventWatch, assert_matches_contract, auth, wait_until, zones
from panel import KEYCLOAK_PUBLIC, WEB_ORIGIN, LiveStream, Panel, user_action

pytestmark = pytest.mark.acceptance

AUDIT = "http://audit:8080"


@pytest.fixture(scope="module")
def people():
    p = {"operator": Panel("operador.demo", "/torre"), "quality": Panel("qualidade.demo", "/quarentena"),
         "manager": Panel("gestor.demo")}
    yield p
    for panel in p.values():
        panel.close()


@pytest.fixture
def actions():
    watch = EventWatch("audit.actions.v1")
    yield watch
    watch.close()


def test_login_gives_each_person_their_profile_and_a_sealed_cookie(people):
    for role, panel in people.items():
        assert panel.me["user"] == {"name": panel.username, "roles": [role]}
        assert set(panel.me) == {"user", "csrfToken", "expiresAt"}
        set_cookie = [v for k, v in panel.callback.headers.multi_items() if k == "set-cookie" and v.startswith("torre_session=")]
        assert len(set_cookie) == 1
        assert all(flag in set_cookie[0] for flag in ("HttpOnly", "SameSite=Strict", "Path=/")), set_cookie[0]
        # The tokens stay on the server side of the cookie: nothing that looks like a JWT reaches the browser.
        assert "eyJ" not in panel.cookie and "eyJ" not in str(panel.me)
    assert people["operator"].callback.headers["location"] == f"{WEB_ORIGIN}/torre"
    assert people["quality"].callback.headers["location"] == f"{WEB_ORIGIN}/quarentena"


def test_reads_through_the_panel_are_the_services_own_data(people):
    panel = people["operator"]
    r = panel.get("/api/zones")
    assert r.status_code == 200, r.text
    assert {z["code"] for z in r.json()["zones"]} == set(zones())
    for path, params in [("/api/lots", {"zone": "CF-01"}), ("/api/holds", {"status": "OPEN"}), ("/api/orders", None),
                         ("/api/excursions", {"zone": "CF-01", "limit": "5"}), ("/api/zones/CF-01/readings", {"minutes": "10"}),
                         ("/api/flags", None), ("/api/simulator/status", None), ("/api/yard", None),
                         ("/api/yard/visits", {"status": "DEPARTED", "limit": "5"}), ("/api/yard/report", {"hours": "24"})]:
        r = panel.get(path, params)
        assert r.status_code == 200, f"{path}: {r.status_code} {r.text[:200]}"
    assert panel.get("/api/audit/entries").status_code == 403
    assert people["quality"].get("/api/audit/entries", {"limit": "5"}).status_code == 200


def test_07_through_the_panel_the_operator_cannot_release_and_the_attempt_is_in_the_trail(people, actions):
    hold = str(uuid.uuid4())
    r = people["operator"].post(f"/api/holds/{hold}/decision",
                                {"decision": "RELEASED", "justification": "Tentativa de liberar sem o perfil de qualidade."})
    assert r.status_code == 403, r.text
    assert "qualidade" in r.json()["error"]
    rec = actions.wait_for("tentativa negada do operador", lambda e: e["subject"] == hold)
    assert_matches_contract(rec["value"], rec["key"])
    data = rec["value"]["data"]
    assert (data["action"], data["outcome"], data["target"]) == ("quarantine.release", "DENIED", {"kind": "HOLD", "id": hold})
    assert data["actor"]["name"] == "operador.demo" and data["actor"]["roles"] == ["operator"]
    # The audit service keeps it in the excursion's (here: the attempt's own) timeline.
    corr = rec["value"]["correlationid"]
    wait_until("tentativa na trilha de auditoria", lambda: any(
        e["eventId"] == rec["value"]["id"] for e in httpx.get(f"{AUDIT}/timeline/{corr}", headers=auth(), timeout=10).json()["entries"]),
        timeout=30)


def test_08_through_the_panel_a_release_without_justification_is_refused_and_recorded(people, actions):
    hold = str(uuid.uuid4())
    r = people["quality"].post(f"/api/holds/{hold}/decision", {"decision": "RELEASED"})
    assert r.status_code == 400
    assert r.json() == {"error": "a justificativa é obrigatória"}
    rec = actions.wait_for("liberação sem justificativa", lambda e: e["subject"] == hold)
    assert_matches_contract(rec["value"], rec["key"])
    assert (rec["value"]["data"]["outcome"], rec["value"]["data"]["reason"]) == ("FAILED", "a justificativa é obrigatória")


def test_order_actions_need_operations_and_every_attempt_is_recorded(people, actions):
    order = str(uuid.uuid4())
    assert people["quality"].post(f"/api/orders/{order}/pick").status_code == 403
    r = people["operator"].post(f"/api/orders/{order}/pick")
    assert r.status_code == 404, r.text  # allowed profile, order that does not exist
    denied = actions.wait_for("separação negada", lambda e: e["subject"] == order and e["data"]["outcome"] == "DENIED")
    failed = actions.wait_for("separação sem pedido", lambda e: e["subject"] == order and e["data"]["outcome"] == "FAILED")
    for rec in (denied, failed):
        assert_matches_contract(rec["value"], rec["key"])
        assert rec["value"]["data"]["action"] == "order.pick"
    assert people["operator"].post(f"/api/orders/{order}/explodir").status_code == 400


def test_a_dock_approved_in_the_panel_is_in_the_timeline_of_the_stay(people, actions):
    """From the gate reader to the person who approved: one correlation id, the stay's own, in the audit trail."""
    from yard import arrive, empty_yard, suggestion_for

    empty_yard()
    try:
        v = arrive("CAM-900701")
        s = wait_until("sugestão de doca", lambda: suggestion_for("CAM-900701"), 10, 0.3)
        url = f"/api/yard/suggestions/{s['suggestionId']}/decision"
        assert people["quality"].post(url, {"decision": "APPROVED"}).status_code == 403
        r = people["operator"].post(url, {"decision": "APPROVED"})
        assert r.status_code == 200, r.text
        denied = actions.wait_for("aprovação negada", lambda e: e["subject"] == s["suggestionId"] and e["data"]["outcome"] == "DENIED")
        approved = actions.wait_for("aprovação", lambda e: e["subject"] == s["suggestionId"] and e["data"]["outcome"] == "ALLOWED")
        for rec in (denied, approved):
            assert_matches_contract(rec["value"], rec["key"])
        assert approved["value"]["correlationid"] == v["visitId"]
        assert approved["value"]["data"]["reason"] == f"{v['visitCode']} · CAM-900701 · {s['dockCode']}"

        def timeline():
            entries = people["quality"].get(f"/api/timeline/{v['visitId']}").json()["entries"]
            return entries if {"torre.audit.user.action.v1", "torre.yard.suggestion.decided.v1"} <= {e["type"] for e in entries} else None
        entries = wait_until("a permanência na trilha", timeline, 30)
        assert [e["type"].split(".")[-3] + "." + e["type"].split(".")[-2] for e in entries if e["type"].startswith("torre.yard.")] == [
            "status.changed", "dock.suggested", "suggestion.decided", "status.changed"]
        assert all(len(e["hash"]) == 64 and len(e["prevHash"]) == 64 for e in entries)
        assert [e["actor"]["name"] for e in entries if e["type"] == "torre.audit.user.action.v1"] == ["operador.demo"]
    finally:
        empty_yard()


def test_simulator_commands_only_for_the_manager_and_recorded(people, actions):
    assert people["operator"].post("/api/simulator/commands", {"command": "normal"}).status_code == 403
    r = people["manager"].post("/api/simulator/commands", {"command": "normal"})
    assert r.status_code == 200, r.text
    rec = actions.wait_for("comando do gestor", lambda e: e["subject"] == "normal" and e["data"]["outcome"] == "ALLOWED")
    assert_matches_contract(rec["value"], rec["key"])
    assert rec["value"]["data"]["actor"]["name"] == "gestor.demo"
    assert rec["value"]["data"]["reason"] == r.json()["message"]


def test_live_events_reach_the_panel_with_reconnection_and_audit_events_only_reach_auditors(people):
    manager, operator = people["manager"], people["operator"]
    m = LiveStream(manager.cookie)
    o = LiveStream(operator.cookie)
    try:
        for s in (m, o):
            assert s.status == 200
            assert s.headers["content-type"].startswith("text/event-stream")
            s.wait_for("boas-vindas", lambda f: f.get("event") == "hello", timeout=5)
        assert manager.post("/api/simulator/commands", {"command": "normal"}).status_code == 200
        first = m.wait_for("ação do gestor ao vivo", lambda f: user_action(f, "simulator.command", "normal"))
        o.read(3)
        assert not [f for f in o.frames if f.get("event", "").startswith("torre.audit.")], "evento da trilha chegou ao operador"
    finally:
        m.close()
        o.close()

    # Disconnected: a second action happens. A probe stream proves the BFF has it before the reconnection.
    probe = LiveStream(manager.cookie)
    assert manager.post("/api/simulator/commands", {"command": "normal"}).status_code == 200
    missed = probe.wait_for("segunda ação", lambda f: user_action(f, "simulator.command", "normal"))
    probe.close()

    again = LiveStream(manager.cookie, last_event_id=first["id"])
    try:
        again.read(2)
        ids = [f.get("id") for f in again.frames]  # the replay may come in the same packet as the headers
        assert missed["id"] in ids, f"evento perdido não foi reenviado: {ids}"
        assert first["id"] not in ids
    finally:
        again.close()

    stale = LiveStream(manager.cookie, last_event_id="outro-processo:5")
    try:
        stale.wait_for("pedido de recarga", lambda f: f.get("event") == "resync", timeout=5)
    finally:
        stale.close()


def test_logout_needs_the_anti_forgery_token_and_clears_the_session():
    panel = Panel("operador.demo")
    try:
        assert panel.post("/auth/logout", csrf=None).status_code == 403
        assert panel.get("/auth/me").status_code == 200
        r = panel.post("/auth/logout")
        assert r.status_code == 200, r.text
        assert r.json()["logoutUrl"].startswith(f"{KEYCLOAK_PUBLIC}/protocol/openid-connect/logout?")
        assert "torre_session" not in [c.name for c in panel.client.cookies.jar]
        assert panel.get("/auth/me").status_code == 401
    finally:
        panel.close()


def test_tv_mode_shows_what_the_services_have_without_login():
    """TV mode (docs/decisoes/0020-modo-tv.md): without any cookie, the snapshot shows the same zones, open
    quarantines and blocked orders that the services have (within its 3 s cache)."""
    from helpers import INVENTORY, ORDERS

    h = auth()

    def matches():
        snap = httpx.get("http://bff:4000/tv/snapshot", timeout=10).json()
        real = zones()
        holds = httpx.get(f"{INVENTORY}/holds", params={"status": "OPEN"}, headers=h, timeout=10).json()["holds"]
        blocked = httpx.get(f"{ORDERS}/orders", params={"status": "BLOCKED"}, headers=h, timeout=10).json()["orders"]
        same = (
            {z["code"] for z in snap["zones"]} == set(real)
            and all(z["status"] == real[z["code"]]["status"] for z in snap["zones"])
            and snap["totals"]["quarantinedLots"] == min(len(holds), snap["listCap"])
            and snap["totals"]["blockedOrders"] == min(len(blocked), snap["listCap"])
            and all(z["quarantinedLots"] == sum(1 for x in holds if x["zoneCode"] == z["code"]) for z in snap["zones"])
        )
        return same and snap

    snap = wait_until("modo TV igual aos serviços", matches, 30, every=1)
    assert snap["totals"]["sensorsWithoutSignal"] == sum(z["sensors"]["noSignal"] for z in snap["zones"])
    assert snap["totals"]["openExcursions"] == sum(1 for z in snap["zones"] if z["excursion"])
