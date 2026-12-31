"""Acceptance tests of the alerts central (Etapa 9), against the running stack.

The central acts on nothing: it hears the events of every domain and puts in one queue what needs a person.
So every situation here is made in its own domain (a truck that waits, a chamber that warms up, an altered
record of the trail) and the test looks at what reaches the queue, and at how it leaves it."""

import time
import uuid

import httpx
import pytest

import alerts
from helpers import (EventWatch, assert_matches_contract, auth, holds, inject_excursion, new_ready_order, order, parse_ts,
                     release_holds_of, release_open_holds, wait_until)
from test_audit import AUDIT, admin, middle_record
from yard import arrive, empty_yard, post, yard

pytestmark = pytest.mark.acceptance

TOPIC = "alerts.events.v1"
WHY = "Motivo escrito pelo teste de aceite."
OVERDUE = 539  # yard minutes: past the five hours of the law
LATE = 240     # not past yet, but an ordinary operation no longer fits


@pytest.fixture
def controlled_yard():
    empty_yard()
    yield
    empty_yard()


def changes(watch: EventWatch, occurrence_id: str) -> list[str]:
    return [r["value"]["data"]["change"] for r in watch.records if r["value"]["subject"] == occurrence_id]


def changed(occurrence_id: str, change: str):
    return lambda e: e["subject"] == occurrence_id and e["data"]["change"] == change


def test_a_late_truck_is_taken_by_somebody_or_goes_to_management(controlled_yard):
    """Two trucks past the limit. One is taken by the operator; nobody takes the other."""
    watch = EventWatch(TOPIC)
    try:
        forgotten_truck = arrive("CAM-910001", waited_minutes=OVERDUE)
        taken_truck = arrive("CAM-910002", waited_minutes=OVERDUE, capacityKg=15000, vehicleType="TRUCK")
        forgotten, taken = alerts.appears("TRUCK_WAIT", "CAM-910001"), alerts.appears("TRUCK_WAIT", "CAM-910002")
        for o, truck in ((forgotten, forgotten_truck), (taken, taken_truck)):
            assert (o["severity"], o["status"], o["domain"], o["profile"]) == ("CRITICAL", "OPEN", "yard", "operator"), o
            assert o["centsPerHour"] == truck["centsPerHour"], "o custo por hora é o do pátio"
            # Already past the deadline: the whole horizon (two hours of the yard) is lost.
            assert o["lossCents"] == 2 * truck["centsPerHour"], o

        # The queue: among two critical ones that nobody took, first the one that loses more.
        def position(occurrence_id: str) -> int:
            return [o["occurrenceId"] for o in alerts.get("/board")["occurrences"]].index(occurrence_id)
        assert position(forgotten["occurrenceId"]) < position(taken["occurrenceId"])

        r = alerts.acknowledge(taken["occurrenceId"])
        assert r.status_code == 200 and r.json()["occurrence"]["assigneeName"] == "operador.demo", r.text
        again = alerts.acknowledge(taken["occurrenceId"])
        assert again.status_code == 409 and "já está com você" in again.text, again.text
        other = alerts.acknowledge(taken["occurrenceId"], "qualidade.demo")
        assert other.status_code == 409 and "já está com operador.demo" in other.text, other.text

        # The demo profile gives one minute to take a critical one.
        limit = (parse_ts(forgotten["ackDueAt"]) - parse_ts(alerts.get("/board")["at"])).total_seconds()
        assert limit <= 60, forgotten
        sent = watch.wait_for("envio à gestão", changed(forgotten["occurrenceId"], "ESCALATED"), timeout=max(limit, 0) + 15)
        assert sent["value"]["data"]["profile"] == "manager"
        now = alerts.one(forgotten["occurrenceId"])["occurrence"]
        assert now["escalatedAt"] and now["profile"] == "manager" and now["status"] == "OPEN", now
        time.sleep(3)  # more rounds: it goes to management once
        watch.wait_for("envio", changed(forgotten["occurrenceId"], "ESCALATED"), timeout=5)
        assert changes(watch, forgotten["occurrenceId"]).count("ESCALATED") == 1
        assert "ESCALATED" not in changes(watch, taken["occurrenceId"]), "foi à gestão uma ocorrência que já tinha dono"

        # The trucks leave: both end by themselves, as resolved.
        empty_yard()
        for o in (forgotten, taken):
            end = alerts.ends(o["occurrenceId"])
            assert end["occurrence"]["closedAs"] == "RESOLVED", end
            assert end["steps"][-1]["byKind"] == "system", end
            watch.wait_for("fim", changed(o["occurrenceId"], "CLOSED"), timeout=10)
        steps = [s["change"] for s in alerts.one(taken["occurrenceId"])["steps"]]
        assert steps == ["OPENED", "ACKNOWLEDGED", "CLOSED"], steps
        mine = [r for r in watch.records if r["value"]["subject"] in (forgotten["occurrenceId"], taken["occurrenceId"])]
        assert len(mine) == 6, [r["value"]["data"]["change"] for r in mine]
        for r in mine:
            assert_matches_contract(r["value"], r["key"])
        assert len({r["value"]["id"] for r in mine}) == 6
    finally:
        watch.close()


def test_the_same_situation_is_one_occurrence_and_gets_worse_once(controlled_yard):
    watch = EventWatch(TOPIC)
    try:
        arrive("CAM-910003", waited_minutes=LATE)
        o = alerts.appears("TRUCK_WAIT", "CAM-910003")
        assert o["severity"] == "ATTENTION" and o["dueAt"], o
        assert 0 <= o["lossCents"] < 2 * o["centsPerHour"], "antes do limite só conta a parte do horizonte que passa dele"
        # The remaining hour of the yard passes in about 20 s with the clock of the demonstration.
        watch.wait_for("piora", changed(o["occurrenceId"], "RAISED"), timeout=60 * 60 / yard()["clockSpeed"] + 20)
        worse = alerts.running("TRUCK_WAIT", "CAM-910003")
        assert worse["occurrenceId"] == o["occurrenceId"] and worse["severity"] == "CRITICAL", worse
        assert changes(watch, o["occurrenceId"]) == ["OPENED", "RAISED"]
    finally:
        watch.close()


def test_a_situation_that_still_exists_is_not_hidden_by_one_click(controlled_yard):
    arrive("CAM-910004", waited_minutes=OVERDUE)
    o = alerts.appears("TRUCK_WAIT", "CAM-910004")
    key = o["occurrenceId"]
    assert not o["manual"]
    refused = [
        (alerts.close(key, "RESOLVED", WHY), 409, "termina sozinha"),
        (alerts.close(key, "DISMISSED", WHY, "operador.demo"), 403, "só a gestão"),
        (alerts.close(key, "DISMISSED", ""), 400, "justificativa"),
        (alerts.close(key, "APAGADA", WHY), 400, "inválido"),
        (alerts.close(str(uuid.uuid4()), "DISMISSED", WHY), 404, "não encontrada"),
        (alerts.acknowledge(str(uuid.uuid4())), 404, "não encontrada"),
        (alerts.acknowledge("nao-e-um-id"), 400, "inválido"),
    ]
    for r, status, words in refused:
        assert r.status_code == status and words in r.text.lower(), f"{status} {words}: {r.status_code} {r.text}"
    assert alerts.one(key)["occurrence"]["status"] == "OPEN"

    r = alerts.close(key, "DISMISSED", WHY)
    assert r.status_code == 200 and r.json()["occurrence"]["closedAs"] == "DISMISSED", r.text
    last = alerts.one(key)["steps"][-1]
    assert (last["byName"], last["justification"]) == ("gestor.demo", WHY), last
    assert alerts.acknowledge(key).status_code == 409 and alerts.close(key, "DISMISSED", WHY).status_code == 409

    # What a person decided is in the audit trail, with the name and the reason.
    def recorded():
        r = httpx.get(f"{AUDIT}/timeline/{o['correlationId']}", headers=auth("qualidade.demo"), timeout=10)
        return [e for e in r.json()["entries"] if e["topic"] == TOPIC and WHY in str(e)] if r.status_code == 200 else None
    assert wait_until("decisão na trilha", recorded, timeout=20), "a decisão não chegou à trilha"


def test_a_warm_chamber_reaches_the_queue_as_one_story():
    """An excursion holds a lot, the lot holds an order: three domains, and the central shows what they share."""
    release_open_holds()
    ready = new_ready_order("DEP-ALFA", "AM-TOSS-120")["order"]
    excursion = inject_excursion("SECA")
    try:
        wait_until("pedido bloqueado", lambda: order(ready["orderId"])["order"]["status"] == "BLOCKED", 60)
        blocked = alerts.appears("ORDER_BLOCKED", ready["orderNumber"], 20)
        assert blocked["domain"] == "orders" and blocked["severity"] == "ATTENTION", blocked
        held = {h["holdId"] for h in holds(excursion_id=excursion)}
        open_now = alerts.get("/occurrences", status="OPEN", limit=200)["occurrences"]
        lots = [o for o in open_now if o["kind"] == "QUARANTINE"]
        assert lots and all(o["profile"] == "quality" and o["domain"] == "inventory" for o in lots), lots

        shown = next(o for o in alerts.get("/board")["occurrences"] if o["occurrenceId"] == blocked["occurrenceId"])
        keys = {r["key"] for r in shown["related"] if r["kind"] == "QUARANTINE"}
        assert keys and all(k.startswith("hold:") and k.removeprefix("hold:") in held for k in keys), shown["related"]
        r = alerts.close(lots[0]["occurrenceId"], "RESOLVED", WHY, "qualidade.demo")
        assert r.status_code == 409, "fechar a ocorrência não pode valer como decisão da qualidade"
    finally:
        release_holds_of(excursion)
    # The decision belongs to quality; once it is made, the queue empties by itself.
    end = alerts.ends(blocked["occurrenceId"], 60)["occurrence"]
    assert end["closedAs"] == "RESOLVED", end
    wait_until("quarentenas encerradas", lambda: not [
        o for o in alerts.get("/occurrences", status="OPEN", limit=200)["occurrences"] if o["kind"] == "QUARANTINE"], 30)


def test_an_altered_audit_record_is_found_without_anybody_asking():
    """Nobody presses "verificar": the audit service walks its chain and the central announces the break."""
    with admin() as db:
        row = middle_record(db)
        seq, content = row[0], row[16]
        db.execute("SET session_replication_role = replica")
        try:
            db.execute("UPDATE audit_entries SET content = %s WHERE seq = %s", (content.replace("torre", "t0rre", 1), seq))
            o = alerts.appears("AUDIT_BROKEN", "audit", timeout=100)
        finally:
            db.execute("UPDATE audit_entries SET content = %s WHERE seq = %s", (content, seq))
            db.execute("SET session_replication_role = origin")
    assert (o["severity"], o["domain"], o["profile"], o["manual"]) == ("CRITICAL", "audit", "manager", True), o
    assert alerts.service("audit")["status"] == "UP", "uma trilha quebrada não é um serviço fora do ar"
    wait_until("cadeia íntegra de novo", lambda: "chain" not in alerts.service("audit")["missing"], timeout=100, every=2)
    # No event ends it: somebody looks into it and says what happened.
    assert alerts.running("AUDIT_BROKEN", "audit")["occurrenceId"] == o["occurrenceId"]
    assert alerts.close(o["occurrenceId"], "RESOLVED", WHY).status_code == 200


def test_the_report_counts_what_happened_in_each_domain(controlled_yard):
    def line(kind: str) -> dict:
        return next((x for x in alerts.get("/report", hours=1)["lines"] if x["kind"] == kind), {"opened": 0, "points": [0], "openNow": 0})
    before, totals = line("TRUCK_WAIT"), alerts.get("/report", hours=1)["totals"]
    arrive("CAM-910005", waited_minutes=OVERDUE)
    o = alerts.appears("TRUCK_WAIT", "CAM-910005")
    assert alerts.acknowledge(o["occurrenceId"]).status_code == 200
    report = alerts.get("/report", hours=1)
    after = next(x for x in report["lines"] if x["kind"] == "TRUCK_WAIT")
    assert after["domain"] == "yard" and after["openNow"] == before["openNow"] + 1, after
    assert after["opened"] == before["opened"] + 1 and sum(after["points"]) == after["opened"], after
    assert report["totals"]["opened"] == totals["opened"] + 1, report["totals"]
    for period in (1, 24):  # the lines, the curves and the totals are the same count
        r = alerts.get("/report", hours=period)
        assert sum(x["opened"] for x in r["lines"]) == r["totals"]["opened"] == sum(sum(x["points"]) for x in r["lines"]), r["totals"]
        assert sum(x["openNow"] for x in r["lines"]) == r["totals"]["openNow"], r["totals"]
        assert len(r["services"]) == 6 and all(len(x["points"]) == 24 for x in r["lines"])
    assert report["totals"]["medianAckSeconds"] is not None
    post("/visits/" + next(v["visitId"] for v in yard()["visits"]) + "/step", {"step": "DEPARTED", "justification": WHY}, "gestor.demo")
    alerts.ends(o["occurrenceId"])
