"""Acceptance tests of the orders service (Etapa 4), against the running stack.

Spec acceptance tests covered here: 4 (orders side: the same QuarantineApplied 3 times blocks once),
5 (quarantine and shipment at the same time, 100 times: blocked stock never ships, balances never go
negative) and 7 (orders side: actions need the operator or manager role). Also: reservation by FEFO,
blocking only the orders that use the affected stock, unblocking after release, reallocation."""

import json
import threading
import time
import uuid
from collections import Counter

import pytest
from kafka import KafkaProducer

from helpers import (KAFKA, EventWatch, act, ago, assert_matches_contract, balances, create_order,
                     excursion_opened_event, flags, holds, inject_excursion, log, lot_movements, new_ready_order, order,
                     orders_get, produce, release_holds_of, release_open_holds, utc, wait_until)

pytestmark = pytest.mark.acceptance

ORDERS_TOPIC = "orders.events.v1"
INVENTORY_TOPIC = "inventory.events.v1"
STATUS_CHANGED = "torre.orders.order.status.changed.v1"


def status_of(order_id: str) -> str:
    return order(order_id)["order"]["status"]


def shipments_of(order_id: str, lot_id: str) -> list[dict]:
    return [m for m in lot_movements(lot_id) if m["type"] == "SHIPMENT" and m["referenceId"] == order_id]


def assert_balances_consistent(zone_code: str | None = None) -> None:
    bad = [b for b in balances(zone_code) if b["onHand"] < 0 or b["reserved"] < 0 or b["reserved"] > b["onHand"]]
    assert not bad, f"saldo negativo ou reserva maior que o saldo: {bad}"


@pytest.fixture(autouse=True)
def no_open_quarantine():
    release_open_holds()
    yield
    release_open_holds()


def test_seed_orders_are_reserved_by_fefo():
    def settled():
        current = orders_get("/orders")["orders"]
        seed = [o for o in current if o["orderNumber"] < "PED-000200"]
        return seed if seed and all(o["status"] != "CREATED" for o in seed) else None
    seed = wait_until("pedidos do seed reservados", settled, timeout=60)
    assert len(seed) == 15
    log("pedidos do seed: " + ", ".join(f"{k}={v}" for k, v in sorted(Counter(o["status"] for o in seed).items())))
    for o in seed:
        detail = order(o["orderId"])
        if o["status"] in ("RESERVED", "PICKING", "READY"):
            wanted = {l["productSku"]: l["quantity"] for l in detail["lines"]}
            got = sum(a["quantity"] for a in detail["allocations"])
            assert got == sum(wanted.values()), (o["orderNumber"], detail["allocations"], wanted)
            assert all(a["expiresOn"] >= time.strftime("%Y-%m-%d") for a in detail["allocations"]), "lote vencido reservado"
        assert detail["history"][0]["from"] is None and detail["history"][0]["to"] == "CREATED"


def test_order_goes_from_created_to_shipped_and_the_stock_leaves_by_grpc():
    watch = EventWatch(ORDERS_TOPIC)
    try:
        detail = new_ready_order("DEP-BETA", "AM-VITC-1G", 2)
        oid = detail["order"]["orderId"]
        alloc = detail["allocations"]
        assert sum(a["quantity"] for a in alloc) == 2 and all(a["positionCode"].startswith("SECA") for a in alloc)
        r = act(oid, "ship")
        assert r.status_code == 200, r.text
        assert r.json()["order"]["status"] == "SHIPPED" and r.json()["order"]["shippedAt"]
        for a in alloc:
            moved = shipments_of(oid, a["lotId"])
            assert [m["quantityDelta"] for m in moved] == [-a["quantity"]], moved
        assert act(oid, "ship").status_code == 409, "um pedido expedido não sai de novo"
        assert act(oid, "cancel").status_code == 409, "um pedido expedido não é cancelado"
        seq = []
        for to in ("CREATED", "RESERVED", "PICKING", "READY", "SHIPPED"):
            rec = watch.wait_for(f"OrderStatusChanged -> {to}", lambda e, to=to: e["type"] == STATUS_CHANGED
                                 and e["data"]["orderId"] == oid and e["data"]["to"] == to)
            assert_matches_contract(rec["value"], rec["key"])
            seq.append((rec["value"]["data"]["from"], to))
        assert seq == [(None, "CREATED"), ("CREATED", "RESERVED"), ("RESERVED", "PICKING"), ("PICKING", "READY"), ("READY", "SHIPPED")]
        assert [h["to"] for h in order(oid)["history"]] == ["CREATED", "RESERVED", "PICKING", "READY", "SHIPPED"]
    finally:
        watch.close()


def test_quarantine_blocks_only_orders_using_the_stock_and_release_unblocks():
    watch = EventWatch(ORDERS_TOPIC)
    try:
        hit = new_ready_order("DEP-ALFA", "AM-TOSS-120")
        hit_id = hit["order"]["orderId"]
        r = create_order("DEP-ALFA", "RF-DERM-02", 1)
        assert r.status_code == 201, r.text
        other = r.json()
        other_id = other["order"]["orderId"]
        assert other["order"]["status"] == "RESERVED" and not other["allocations"][0]["positionCode"].startswith("SECA")

        exc_id = inject_excursion("SECA")
        blocked = wait_until("pedido bloqueado pela quarentena", lambda: (d := order(hit_id))["order"]["status"] == "BLOCKED" and d, 60)
        assert blocked["order"]["blockCode"] == "QUARANTINE" and blocked["order"]["statusBeforeBlock"] == "READY"
        assert {b["status"] for b in blocked["blocks"]} == {"OPEN"} and blocked["blocks"][0]["excursionId"] == exc_id
        rec = watch.wait_for("OrderStatusChanged -> BLOCKED", lambda e: e["type"] == STATUS_CHANGED
                             and e["data"]["orderId"] == hit_id and e["data"]["to"] == "BLOCKED")
        assert_matches_contract(rec["value"], rec["key"])
        assert rec["value"]["data"]["reason"]["code"] == "QUARANTINE" and rec["value"]["data"]["reason"]["excursionId"] == exc_id
        assert status_of(other_id) == "RESERVED", "pedido com saldo em outra zona não pode ser bloqueado"

        r = act(hit_id, "ship")
        assert r.status_code == 409, r.text
        assert not shipments_of(hit_id, hit["allocations"][0]["lotId"])

        release_holds_of(exc_id)
        wait_until("pedido volta para READY depois da liberação", lambda: status_of(hit_id) == "READY", 60)
        r = act(hit_id, "ship")
        assert r.status_code == 200, r.text
        assert act(other_id, "cancel").status_code == 200
    finally:
        watch.close()


def test_blocked_order_is_reallocated_to_another_available_lot():
    r = create_order("DEP-BETA", "RF-INSU-03", 1)
    assert r.status_code == 201, r.text
    detail = r.json()
    oid = detail["order"]["orderId"]
    before = detail["allocations"]
    assert detail["order"]["status"] == "RESERVED" and before[0]["positionCode"].startswith("CF-01"), before
    watch = EventWatch(ORDERS_TOPIC)
    try:
        exc_id = inject_excursion("CF-01")
        wait_until("pedido bloqueado", lambda: status_of(oid) == "BLOCKED", 60)
        r = act(oid, "reallocate")
        assert r.status_code == 200, r.text
        after = r.json()
        assert after["order"]["status"] == "RESERVED" and after["blocks"] == []
        assert after["allocations"] and all(a["lotId"] != before[0]["lotId"] and a["positionCode"].startswith("CF-02")
                                            for a in after["allocations"]), after["allocations"]
        rec = watch.wait_for("OrderReallocated", lambda e: e["type"] == "torre.orders.order.reallocated.v1"
                             and e["data"]["orderId"] == oid)
        assert_matches_contract(rec["value"], rec["key"])
        assert rec["value"]["data"]["reallocatedBy"]["name"] == "operador.demo"
        assert [a["lotId"] for a in rec["value"]["data"]["previous"]] == [before[0]["lotId"]]
        release_holds_of(exc_id)
        time.sleep(2)
        assert status_of(oid) == "RESERVED", "a liberação de outra quarentena não mexe no pedido reatendido"
        assert act(oid, "cancel").status_code == 200
    finally:
        watch.close()


def test_04_the_same_quarantine_three_times_blocks_the_order_once():
    detail = new_ready_order("DEP-ALFA", "AM-HIDR-500")
    oid = detail["order"]["orderId"]
    a = detail["allocations"][0]
    exc_id, hold_id, now = str(uuid.uuid4()), str(uuid.uuid4()), utc(ago(0))

    def envelope(type_: str, data: dict) -> dict:
        return {"specversion": "1.0", "id": str(uuid.uuid4()), "type": type_, "source": "/torre/inventory", "time": now,
                "subject": "SECA", "correlationid": exc_id, "datacontenttype": "application/json", "data": data}
    applied = envelope("torre.inventory.quarantine.applied.v1", {
        "excursionId": exc_id, "zoneCode": "SECA", "reason": "TEMPERATURE_EXCURSION", "appliedAt": now,
        "holds": [{"holdId": hold_id, "lotId": a["lotId"], "lotNumber": a["lotNumber"], "productSku": "AM-HIDR-500",
                   "ownerId": "DEP-ALFA", "positionCode": a["positionCode"], "quantity": a["quantity"]}]})
    decided = envelope("torre.inventory.quarantine.decided.v1", {
        "holdId": hold_id, "excursionId": exc_id, "zoneCode": "SECA", "lotId": a["lotId"], "lotNumber": a["lotNumber"],
        "ownerId": "DEP-ALFA", "decision": "RELEASED", "justification": "Mensagem injetada pelo teste de aceite 4.",
        "decidedBy": {"kind": "user", "id": "teste", "name": "teste.aceite"}, "decidedAt": now})
    assert_matches_contract(applied, "SECA")
    assert_matches_contract(decided, "SECA")
    watch = EventWatch(ORDERS_TOPIC)
    try:
        produce(INVENTORY_TOPIC, "SECA", json.dumps(applied).encode(), times=3)
        # Same key, same partition: once the decision is processed, the 3 copies before it were too.
        produce(INVENTORY_TOPIC, "SECA", json.dumps(decided).encode())
        watch.wait_for("pedido de volta a READY", lambda e: e["type"] == STATUS_CHANGED and e["data"]["orderId"] == oid
                       and e["data"]["from"] == "BLOCKED" and e["data"]["to"] == "READY")
        # Events published before the watch started may also arrive here (the outbox is asynchronous).
        mine = [(d["from"], d["to"]) for r in watch.records if r["value"]["type"] == STATUS_CHANGED
                and (d := r["value"]["data"])["orderId"] == oid and "BLOCKED" in (d["from"], d["to"])]
        assert mine == [("READY", "BLOCKED"), ("BLOCKED", "READY")], mine
        history = [(h["from"], h["to"]) for h in order(oid)["history"]]
        assert history.count(("READY", "BLOCKED")) == 1, history
        assert act(oid, "cancel").status_code == 200
    finally:
        watch.close()


def test_the_list_of_open_orders_says_where_each_one_leaves_from():
    ready = new_ready_order("DEP-ALFA", "AM-TOSS-120")["order"]
    def listed():
        return {o["orderId"]: o for o in orders_get("/orders", status="OPEN")["orders"]}
    now = listed()
    assert {o["status"] for o in now.values()} <= {"CREATED", "RESERVED", "PICKING", "READY", "BLOCKED"}
    allocated = {a["positionCode"] for a in order(ready["orderId"])["allocations"]}
    assert allocated and set(now[ready["orderId"]]["positions"]) == allocated
    assert act(ready["orderId"], "ship").status_code == 200
    assert ready["orderId"] not in listed()


def test_07_order_actions_need_operator_or_manager():
    assert create_order("DEP-ALFA", "AM-GAST-20", 1, user=None).status_code == 401
    assert create_order("DEP-ALFA", "AM-GAST-20", 1, user="qualidade.demo").status_code == 403
    r = create_order("DEP-ALFA", "AM-GAST-20", 1, user="gestor.demo")
    assert r.status_code == 201, r.text
    oid = r.json()["order"]["orderId"]
    assert act(oid, "pick", user=None).status_code == 401
    assert act(oid, "pick", user="qualidade.demo").status_code == 403
    assert status_of(oid) == "RESERVED"
    assert act(oid, "pick", user="gestor.demo").status_code == 200
    assert act(oid, "cancel", user="operador.demo").status_code == 200
    assert order(oid)["history"][-1]["actorName"] == "operador.demo"


def test_invalid_orders_and_actions_are_refused():
    r = create_order("alfa", "AM-GAST-20", 0)
    assert r.status_code == 400 and len(r.json()["problems"]) >= 2, r.text
    assert act(str(uuid.uuid4()), "pick").status_code == 404
    r = create_order("DEP-ALFA", "AM-GAST-20", 1)
    oid = r.json()["order"]["orderId"]
    assert act(oid, "explode").status_code == 404
    assert act(oid, "ship").status_code == 409, "pedido RESERVED não pode ser expedido"
    assert act(oid, "cancel").status_code == 200
    r = create_order("DEP-ALFA", "AM-GAST-20", 100000)
    assert r.status_code == 201, r.text
    assert r.json()["order"]["status"] == "BLOCKED" and r.json()["order"]["blockCode"] == "INSUFFICIENT_STOCK"
    assert act(r.json()["order"]["orderId"], "cancel").status_code == 200


RACES = 100


def test_05_quarantine_and_shipment_at_the_same_time_100_times():
    """Each round: an order READY with 1 unit in SECA; the shipment and an excursion.opened for SECA are
    fired a few milliseconds apart. Either the shipment wins (it is then flagged SHIPPED_DURING_EXCURSION) or the quarantine
    wins (nothing leaves and the order is BLOCKED). Never both, never a negative balance."""
    candidates = Counter()
    for b in balances("SECA"):
        if b["status"] == "AVAILABLE":
            candidates[(b["ownerId"], b["productSku"])] += b["available"]
    (owner, sku), available = candidates.most_common(1)[0]
    if available < RACES:
        pytest.fail(f"saldo disponível em SECA insuficiente para {RACES} rodadas ({available}); rode scripts/reset.sh")
    log(f"corrida: {owner} {sku}, {available} unidades disponíveis")

    producer = KafkaProducer(bootstrap_servers=KAFKA, acks="all", client_id="torre-acceptance-race", linger_ms=0)
    watch = EventWatch(INVENTORY_TOPIC)
    outcomes = Counter()
    latencies: list[float] = []
    try:
        for i in range(RACES):
            start = ago(0.2)
            detail = new_ready_order(owner, sku)
            oid, lot_id = detail["order"]["orderId"], detail["allocations"][0]["lotId"]
            ev = excursion_opened_event("SECA", first_out_of_range=start)
            exc_id = ev["data"]["excursionId"]
            body = json.dumps(ev).encode()
            # The shipment (HTTP + JWT + gRPC) is slower than the quarantine (Kafka): it starts first and the
            # excursion follows after 0 to 63 ms, so both sides get to win across the rounds.
            delay = (i % 10) * 0.007
            result: dict = {}

            def ship(oid=oid):
                t0 = time.monotonic()
                result["r"] = act(oid, "ship")
                result["ms"] = (time.monotonic() - t0) * 1000
            shipping = threading.Thread(target=ship)
            shipping.start()
            time.sleep(delay)
            producer.send("telemetry.events.v1", key=b"SECA", value=body).get(timeout=20)
            shipping.join()
            r = result["r"]
            latencies.append(result["ms"])
            watch.wait_for(f"QuarantineApplied da rodada {i}", lambda e: e["type"] == "torre.inventory.quarantine.applied.v1"
                           and e["data"]["excursionId"] == exc_id, timeout=60)
            shipped = shipments_of(oid, lot_id)
            if r.status_code == 200:
                assert status_of(oid) == "SHIPPED"
                assert len(shipped) == 1 and shipped[0]["quantityDelta"] == -1, shipped
                flagged = [f for f in flags() if f["orderId"] == oid and f["excursionId"] == exc_id]
                assert len(flagged) == 1, "saída entre a primeira leitura fora da faixa e o bloqueio precisa ser marcada"
                outcomes["saída venceu (marcada SHIPPED_DURING_EXCURSION)"] += 1
            else:
                assert r.status_code == 409, f"rodada {i}: {r.status_code} {r.text}"
                assert not shipped, f"rodada {i}: saldo em quarentena saiu: {shipped}"
                wait_until("pedido bloqueado", lambda: status_of(oid) == "BLOCKED", 30, every=0.2)
                outcomes["quarentena venceu (nada saiu, pedido bloqueado)"] += 1
                assert act(oid, "cancel").status_code == 200
            assert_balances_consistent("SECA")
            release_holds_of(exc_id)
        log("resultado das 100 rodadas: " + "; ".join(f"{k}: {v}" for k, v in outcomes.items()))
        latencies.sort()
        log(f"saída (HTTP até o fim do gRPC): mediana {latencies[len(latencies) // 2]:.0f} ms, máx {latencies[-1]:.0f} ms")
        assert len(outcomes) == 2, "a corrida precisa produzir os dois desfechos para valer como teste"
        assert sum(outcomes.values()) == RACES
        assert_balances_consistent()
    finally:
        producer.close()
        watch.close()
