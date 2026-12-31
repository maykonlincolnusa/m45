"""Acceptance tests of the yard (Etapa 9), against the running stack.

The truck is seen by the gate and dock readers (MQTT, each with its own credential); people decide through
the API; every step is an event on Kafka. The demo profile runs the yard clock faster than real time, so
the waiting time of a test truck is given in yard minutes (yard.real_seconds)."""

import threading
import time
import uuid

import pytest

from helpers import (EventWatch, act, assert_matches_contract, inject_excursion, new_ready_order, order, release_holds_of,
                     release_open_holds, sim, wait_until)
from yard import (Boards, arrive, at_dock, at_gate, empty_yard, gate_message, get, in_yard, post, real_seconds,
                  suggestion_for, wait_status, yard)

pytestmark = pytest.mark.acceptance

TOPIC = "yard.events.v1"
WHY = "Motivo escrito pelo teste de aceite."


@pytest.fixture(autouse=True)
def controlled_yard():
    empty_yard()
    yield
    empty_yard()


def at_once(n: int, fn) -> list:
    """Runs fn(i) in n threads released together; returns the answers."""
    out: list = [None] * n
    gate = threading.Barrier(n)

    def run(i: int) -> None:
        gate.wait()
        out[i] = fn(i)
    threads = [threading.Thread(target=run, args=(i,)) for i in range(n)]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
    return out


def test_a_whole_stay_seen_by_the_readers_and_decided_by_a_person():
    watch, boards = EventWatch(TOPIC), Boards()
    try:
        v = arrive("CAM-900001", refrigerated=True, operation="LOAD", orderNumber="PED-999999")
        assert v["status"] == "WAITING" and v["excessCents"] == 0 and v["visitCode"].startswith("VIS-")
        # Refrigerated cargo: only dock 1 serves, and nothing moves before a person approves.
        s = wait_until("sugestão de doca", lambda: suggestion_for("CAM-900001"), timeout=10, every=0.3)
        assert s["dockCode"] == "DOCA-01"
        time.sleep(1.5)
        assert in_yard("CAM-900001")["status"] == "WAITING"
        r = post(f"/suggestions/{s['suggestionId']}/decision", {"decision": "APPROVED", "justification": ""})
        assert r.status_code == 200, r.text
        assert (r.json()["visit"]["status"], r.json()["visit"]["dockCode"]) == ("CALLED", "DOCA-01")
        wait_until("a doca 1 chamando o veículo", lambda: boards.shown.get("DOCA-01", {}).get("vehicleCode") == "CAM-900001", 10, 0.3)

        at_dock("DOCA-01", "DOCKED", "CAM-900001")
        wait_status(v["visitId"], "DOCKED")
        at_dock("DOCA-01", "RELEASED", "CAM-900001")
        wait_status(v["visitId"], "RELEASED")
        wait_until("a portaria autorizada a liberar", lambda: "CAM-900001" in boards.shown.get("GATE", {}).get("released", []), 10, 0.3)
        assert boards.shown["DOCA-01"]["vehicleCode"] is None
        at_gate(gate_message("OUT", "CAM-900001"))
        done = wait_status(v["visitId"], "DEPARTED")

        assert done["visit"]["outcome"] == "COMPLETED"
        assert [(s["to"], s["recordedKind"], s["recordedName"]) for s in done["steps"]] == [
            ("WAITING", "system", "leitor portaria-01"), ("CALLED", "user", "operador.demo"), ("DOCKED", "system", "leitor doca-01"),
            ("RELEASED", "system", "leitor doca-01"), ("DEPARTED", "system", "leitor portaria-01")]
        assert boards.largest < 4096

        mine = lambda e: e["correlationid"] == v["visitId"]  # noqa: E731
        watch.wait_for("saída do veículo", lambda e: mine(e) and e["data"].get("to") == "DEPARTED", timeout=15)
        events = [rec for rec in watch.records if mine(rec["value"])]
        for rec in events:
            assert_matches_contract(rec["value"], rec["key"])
        # One partition per stay: the order of the events is the order of the facts.
        assert len({rec["partition"] for rec in events}) == 1
        assert [e["value"]["data"].get("to") or e["value"]["type"].split(".")[-4] + "." + e["value"]["type"].split(".")[-3]
                for e in events if "wait.alerted" not in e["value"]["type"]] == [
            "WAITING", "yard.dock", "yard.suggestion", "CALLED", "DOCKED", "RELEASED", "DEPARTED"]
    finally:
        watch.close()
        boards.close()


def test_the_clock_the_warning_and_both_readings_of_the_law():
    watch = EventWatch(TOPIC)
    try:
        # 4 hours: nothing is due, but a 90-minute operation no longer fits in the 5 hours.
        late = arrive("CAM-900011", waited_minutes=240)
        assert (late["excessCents"], late["fromArrivalCents"], late["risk"]) == (0, 0, "LATE"), late
        # 9 hours with a 30-tonne truck: R$ 300.00 counting only the hours past the limit, R$ 675.00 (the 9
        # hours) or R$ 750.00 (the 10th hour started) counting from the arrival.
        over = arrive("CAM-900012", waited_minutes=539)
        assert over["risk"] == "EXCEEDED" and over["centsPerHour"] == 7500, over
        assert over["excessCents"] == over["excessHours"] * 7500 and over["excessHours"] in (4, 5), over
        assert over["fromArrivalCents"] == over["fromArrivalHours"] * 7500, over
        assert over["fromArrivalHours"] == over["excessHours"] + 5, over
        snapshot = yard()
        assert "não é cobrança" in snapshot["notice"].lower()
        assert snapshot["rule"]["centsPerTonneHour"] == 250 and "ANTT" in snapshot["rule"]["source"]
        assert snapshot["totals"]["excessCents"] >= over["excessCents"]

        level = lambda v, name: lambda e: e["type"].endswith("wait.alerted.v1") and e["subject"] == v["visitId"] and e["data"]["level"] == name  # noqa: E731
        for v, name in ((late, "WARNING"), (over, "EXCEEDED")):
            rec = watch.wait_for(f"aviso {name}", level(v, name), timeout=15)
            assert_matches_contract(rec["value"], rec["key"])
        time.sleep(3)  # three more evaluation rounds: the warning is not repeated
        watch.wait_for("aviso", level(over, "EXCEEDED"), timeout=5)
        assert sum(level(over, "EXCEEDED")(r["value"]) for r in watch.records) == 1
        assert not any(level(over, "WARNING")(r["value"]) for r in watch.records), "aviso de 'falta pouco' depois do limite"
        # The most expensive to delay is the first suggestion.
        first = wait_until("sugestão", lambda: suggestion_for("CAM-900012"), timeout=10, every=0.3)
        assert first["reason"] == "COST_OF_DELAY" and first["avoidsCents"] == 7500, first
    finally:
        watch.close()


def test_two_people_never_send_two_trucks_to_the_same_dock():
    trucks = [arrive(f"CAM-9001{i:02d}") for i in range(12)]
    answers = at_once(12, lambda i: post(f"/visits/{trucks[i]['visitId']}/call", {"dockCode": "DOCA-02", "justification": ""},
                                         ("operador.demo", "gestor.demo")[i % 2]))
    assert sorted(r.status_code for r in answers) == [200] + [409] * 11, [r.text for r in answers]
    assert all("já tem um veículo" in r.json()["error"] for r in answers if r.status_code == 409), [r.text for r in answers]
    winner = next(r.json()["visit"] for r in answers if r.status_code == 200)
    assert next(d for d in yard()["docks"] if d["code"] == "DOCA-02")["visitId"] == winner["visitId"]

    # The same suggestion approved by many people at once: one decides, the others are told who did.
    s = wait_until("sugestão para a doca 3", lambda: next((x for x in yard()["suggestions"] if x["dockCode"] == "DOCA-03"), None), 10, 0.3)
    answers = at_once(10, lambda i: post(f"/suggestions/{s['suggestionId']}/decision", {"decision": "APPROVED", "justification": ""},
                                         ("operador.demo", "gestor.demo")[i % 2]))
    assert sorted(r.status_code for r in answers) == [200] + [409] * 9, [r.text for r in answers]
    assert all("já foi decidida por" in r.json()["error"] for r in answers if r.status_code == 409), [r.text for r in answers]


def test_what_cannot_be_done_is_refused_with_the_reason():
    cold = arrive("CAM-900201", refrigerated=True)
    dry = arrive("CAM-900202")

    def refused(r, status: int, text: str) -> None:
        assert r.status_code == status and text in r.json()["error"], f"{r.status_code} {r.text}"
    call = lambda v, dock, user="operador.demo": post(f"/visits/{v['visitId']}/call", {"dockCode": dock, "justification": ""}, user)  # noqa: E731
    refused(call(cold, "DOCA-02"), 409, "é refrigerada")
    refused(call(cold, "DOCA-99"), 404, "doca não encontrada")
    refused(post(f"/visits/{uuid.uuid4()}/call", {"dockCode": "DOCA-02", "justification": ""}), 404, "não encontrada")
    # Blocking a dock is a manager's decision, with a reason, and it takes the suggestion back.
    block = {"status": "BLOCKED", "justification": "Niveladora da doca em manutenção."}
    refused(post("/docks/DOCA-02/status", block, "operador.demo"), 403, "perfil")
    refused(post("/docks/DOCA-02/status", {**block, "justification": ""}, "gestor.demo"), 400, "justificativa")
    assert post("/docks/DOCA-02/status", block, "gestor.demo").status_code == 200
    refused(call(dry, "DOCA-02"), 409, "está bloqueada: Niveladora")
    # A refusal asks why, and the same pair is not suggested again.
    s = wait_until("sugestão para o veículo seco", lambda: suggestion_for("CAM-900202"), 10, 0.3)
    assert s["dockCode"] == "DOCA-03"
    path = f"/suggestions/{s['suggestionId']}/decision"
    refused(post(path, {"decision": "REFUSED", "justification": "não"}), 400, "justificativa")
    assert post(path, {"decision": "REFUSED", "justification": "A equipe desta doca está no intervalo."}).status_code == 200
    refused(post(path, {"decision": "APPROVED", "justification": ""}), 409, "já foi decidida")
    time.sleep(2.5)
    again = suggestion_for("CAM-900202")
    assert again is None or again["dockCode"] != "DOCA-03", again
    # Quality reads the yard and changes nothing.
    assert get("/yard", "qualidade.demo")["totals"]["inYard"] == 2
    refused(call(dry, "DOCA-03", "qualidade.demo"), 403, "perfil")
    # A stay does not go back: a truck that left cannot be called.
    out = post(f"/visits/{dry['visitId']}/step", {"step": "DEPARTED", "justification": WHY})
    assert out.status_code == 200 and out.json()["visit"]["outcome"] == "LEFT_WITHOUT_SERVICE", out.text
    refused(call(dry, "DOCA-03"), 409, "fora do pátio")


def test_repeated_late_and_broken_readings():
    same = gate_message("IN", "CAM-900301")
    at_gate(same, same, same)  # QoS 1 may deliver more than once
    first = wait_until("chegada", lambda: in_yard("CAM-900301"), 10, 0.3)
    # Garbage never stops the queue: the reading published right after it is applied.
    at_gate(b"\x00", b"\xff\xfe", b"{}", b"[" * 3000, {**gate_message("IN", "CAM-900302"), "gateId": "portaria-02"},
            gate_message("IN", "ABC1D23"), gate_message("OUT", "CAM-900399"), gate_message("IN", "CAM-900303"))
    wait_until("a leitura depois do lixo", lambda: in_yard("CAM-900303"), 10, 0.3)
    codes = [v["vehicleCode"] for v in yard()["visits"]]
    assert sorted(codes) == ["CAM-900301", "CAM-900303"], codes
    # A dock reader that sees a truck nobody called: what happened is recorded, and the gate closes the
    # operation when the dock reader misses the end.
    at_dock("DOCA-03", "DOCKED", "CAM-900301")
    wait_status(first["visitId"], "DOCKED")
    at_gate(gate_message("OUT", "CAM-900301"))
    done = wait_status(first["visitId"], "DEPARTED")
    assert [s["to"] for s in done["steps"]] == ["WAITING", "DOCKED", "RELEASED", "DEPARTED"]
    assert "deduzido da saída" in done["steps"][2]["justification"]


def test_a_reader_that_fails_is_replaced_by_a_person():
    """No reader at all: the gate and the dock are recorded by hand, always with a reason and a name."""
    body = {"vehicleCode": "CAM-900401", "vehicleType": "TRUCK", "capacityKg": 14000, "refrigerated": False, "operation": "UNLOAD",
            "carrierCode": "TRN-02", "ownerId": "DEP-BETA", "orderNumber": ""}
    assert post("/visits", {**body, "justification": ""}).status_code == 400
    r = post("/visits", {**body, "justification": "Leitor da portaria sem sinal."})
    assert r.status_code == 201, r.text
    vid = r.json()["visit"]["visitId"]
    assert post("/visits", {**body, "justification": "Leitor da portaria sem sinal."}).status_code == 409  # already inside
    for step, dock in (("DOCKED", "DOCA-02"), ("RELEASED", ""), ("DEPARTED", "")):
        r = post(f"/visits/{vid}/step", {"step": step, "dockCode": dock, "justification": "Leitor da doca sem sinal."})
        assert r.status_code == 200, r.text
    steps = get(f"/visits/{vid}")["steps"]
    assert [(s["to"], s["recordedKind"], s["recordedName"], s["justification"]) for s in steps[1:]] == [
        (to, "user", "operador.demo", "Leitor da doca sem sinal.") for to in ("DOCKED", "RELEASED", "DEPARTED")]


def test_a_truck_whose_order_is_held_takes_no_dock_until_the_order_is_free():
    """The two halves of the warehouse together: the temperature holds the order, and the order holds the truck."""
    release_open_holds()
    ready = new_ready_order("DEP-ALFA", "AM-TOSS-120")["order"]
    excursion = inject_excursion("SECA")
    try:
        wait_until("pedido bloqueado", lambda: order(ready["orderId"])["order"]["status"] == "BLOCKED", 60)
        v = arrive("CAM-900701", operation="LOAD", orderNumber=ready["orderNumber"])
        held = wait_until("carga retida", lambda: (x := in_yard("CAM-900701"))["cargoHeld"] and x, 20, 0.5)
        assert held["orderStatus"] == "BLOCKED" and yard()["totals"]["cargoHeld"] == 1
        time.sleep(2.5)  # two rounds of the engine
        assert suggestion_for("CAM-900701") is None, "sugeriu doca para um caminhão com a carga retida"
        r = post(f"/visits/{v['visitId']}/call", {"dockCode": "DOCA-03"})
        assert r.status_code == 409 and "retida" in r.text, r.text
        # The clock does not stop for that: the truck is waiting all the same.
        assert in_yard("CAM-900701")["elapsedMinutes"] > held["elapsedMinutes"]
    finally:
        release_holds_of(excursion)
    s = wait_until("sugestão depois que a qualidade liberou", lambda: suggestion_for("CAM-900701"), 60, 0.5)
    r = post(f"/suggestions/{s['suggestionId']}/decision", {"decision": "APPROVED", "justification": ""})
    assert r.status_code == 200, r.text
    assert act(ready["orderId"], "ship").status_code == 200


def test_the_simulated_trucks_obey_the_displays():
    """The simulator's truck moves only after a person approves. With the dock reader off, a person takes over."""
    def arrives(code: str) -> tuple[dict, dict]:
        sim("truck-arrival", code)
        v = wait_until(f"{code} no pátio", lambda: in_yard(code), 10, 0.3)
        return v, wait_until("sugestão", lambda: suggestion_for(code), 10, 0.3)

    def approve(s: dict) -> None:
        r = post(f"/suggestions/{s['suggestionId']}/decision", {"decision": "APPROVED", "justification": ""})
        assert r.status_code == 200, r.text

    def by(v: dict) -> list[tuple[str, str]]:
        return [(s["to"], s["recordedName"]) for s in get(f"/visits/{v['visitId']}")["steps"]]
    try:
        v, s = arrives("CAM-106")
        assert v["operation"] == "LOAD" and v["orderNumber"], v
        time.sleep(4)
        assert in_yard("CAM-106")["status"] == "WAITING", "o caminhão andou sem ninguém aprovar"
        approve(s)
        reader = f"leitor {s['dockCode'].lower()}"
        wait_until("operação e saída sem mais ninguém tocar", lambda: in_yard("CAM-106") is None, 60)
        assert by(v) == [("WAITING", "leitor portaria-01"), ("CALLED", "operador.demo"), ("DOCKED", reader),
                         ("RELEASED", reader), ("DEPARTED", "leitor portaria-01")]

        v, s = arrives("CAM-104")
        sim("reader-offline", s["dockCode"].lower())
        approve(s)
        wait_until("aviso de que o caminhão não chegou à doca", lambda: in_yard("CAM-104")["callOverdue"], 30, 0.5)
        assert in_yard("CAM-104")["status"] == "CALLED"
        for step in ("DOCKED", "RELEASED"):
            r = post(f"/visits/{v['visitId']}/step", {"step": step, "dockCode": "", "justification": "Leitor da doca desligado."})
            assert r.status_code == 200, r.text
        wait_until("saída pela portaria", lambda: in_yard("CAM-104") is None, 30)
        assert by(v)[2:] == [("DOCKED", "operador.demo"), ("RELEASED", "operador.demo"), ("DEPARTED", "leitor portaria-01")]
    finally:
        sim("normal")


def test_the_history_and_the_report_count_what_happened():
    before = get("/report", hours=1)
    v = arrive("CAM-900501", waited_minutes=330)
    for step in ({"step": "DOCKED", "dockCode": "DOCA-02"}, {"step": "RELEASED", "dockCode": ""}, {"step": "DEPARTED", "dockCode": ""}):
        assert post(f"/visits/{v['visitId']}/step", {**step, "justification": WHY}).status_code == 200
    after = get("/report", hours=1)
    fixed = get(f"/visits/{v['visitId']}")["visit"]
    assert fixed["excessCents"] >= 7500
    assert after["stays"] == before["stays"] + 1 and after["withinLimit"] == before["withinLimit"]
    assert after["excessCents"] == before["excessCents"] + fixed["excessCents"]
    # After the release the amount does not move any more, whatever the clock does.
    time.sleep(max(1.0, min(5.0, real_seconds(5))))
    assert get(f"/visits/{v['visitId']}")["visit"]["excessCents"] == fixed["excessCents"]
    # Pages do not repeat or skip a stay.
    page = get("/visits", limit=2)
    assert page["visits"][0]["visitId"] == v["visitId"]
    if "nextBefore" in page:
        following = get("/visits", limit=2, before=page["nextBefore"])["visits"]
        assert not {x["visitId"] for x in following} & {x["visitId"] for x in page["visits"]}
