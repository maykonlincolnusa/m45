"""Acceptance tests of the inventory (Etapa 3), against the running stack with the `demo` profile.

Spec acceptance tests covered here: 4 (the same message 3 times has a single effect, on the inventory
side), 6 (the end of the excursion releases no lot), 7 (operator gets 403 when deciding; the panel is
in Etapa 5), 8 (a decision without justification is refused) and 11 (a lot in another zone stays
available). Test 9 (inventory stopped during an excursion) is in test_inventory_restart.py."""

import base64
import json
import uuid

import pytest

from helpers import (EventWatch, ago, assert_matches_contract, balances, decide, excursions, holds, log,
                     make_zone_quiet, produce, release_open_holds, sim, utc, wait_until, zones)

pytestmark = pytest.mark.acceptance

INVENTORY_TOPIC = "inventory.events.v1"


def stock_key(b: dict) -> tuple[str, str]:
    return b["lotId"], b["positionCode"]


def good(excursion: dict, zone_code: str) -> set[tuple[str, str]]:
    """What could be used in the zone before the excursion. A lot rejected earlier by the quality team stays rejected."""
    return {k for k, b in excursion["before"].items() if b["zoneCode"] == zone_code and b["status"] == "AVAILABLE"}


@pytest.fixture(scope="module")
def excursion():
    """One real excursion in CF-01, driven by the simulator, shared by the tests of this module."""
    if zones()["CF-01"]["profile"]["name"] != "demo":
        pytest.fail("os testes de aceite usam o perfil demo: TELEMETRY_PROFILE=demo no .env")
    make_zone_quiet("CF-01")
    release_open_holds()
    before = {stock_key(b): b for b in balances()}
    watch = EventWatch(INVENTORY_TOPIC)
    try:
        sim("cooling-failure", "CF-01")
        opened = wait_until("excursão aberta em CF-01", lambda: excursions("CF-01", "OPEN"), timeout=150)[0]
        exc_id = opened["excursionId"]
        log(f"excursão {exc_id} aberta na telemetria")
        applied = watch.wait_for("QuarantineApplied da excursão",
                                 lambda e: e["type"] == "torre.inventory.quarantine.applied.v1"
                                 and e["data"]["excursionId"] == exc_id, timeout=60)
        yield {"id": exc_id, "before": before, "applied": applied, "watch": watch}
    finally:
        sim("normal")
        watch.close()
        release_open_holds()


def test_quarantine_covers_every_balance_of_the_zone_with_a_contract_valid_event(excursion):
    ev = excursion["applied"]["value"]
    assert_matches_contract(ev, excursion["applied"]["key"])
    assert ev["correlationid"] == excursion["id"], "o correlationid nasce na excursão"
    cf01_stock = {k for k, b in excursion["before"].items() if b["zoneCode"] == "CF-01" and b["onHand"] > 0}
    held = {(h["lotId"], h["positionCode"]) for h in holds(excursion_id=excursion["id"])}
    in_event = {(h["lotId"], h["positionCode"]) for h in ev["data"]["holds"]}
    assert cf01_stock, "o seed precisa ter saldo em CF-01"
    assert held == cf01_stock, "a quarentena precisa atingir todo o saldo da zona, de qualquer depositante"
    assert in_event == cf01_stock
    owners = {b["ownerId"] for k, b in excursion["before"].items() if k in cf01_stock}
    log(f"{len(held)} saldos em quarentena, de {len(owners)} depositantes")
    now = {stock_key(b): b for b in balances("CF-01")}
    assert good(excursion, "CF-01"), "precisa haver saldo disponível em CF-01"
    assert all(now[k]["status"] == "QUARANTINE" for k in good(excursion, "CF-01"))


def test_11_lots_in_other_zones_stay_available(excursion):
    others_before = {k: b for k, b in excursion["before"].items() if b["zoneCode"] != "CF-01"}
    others_now = {stock_key(b): b for b in balances() if b["zoneCode"] != "CF-01"}
    changed = [k for k, b in others_before.items() if others_now[k]["status"] != b["status"]]
    assert not changed, f"saldos fora de CF-01 mudaram de situação: {changed}"
    assert not [h for h in holds(excursion_id=excursion["id"]) if h["zoneCode"] != "CF-01"]
    # The same lot stored in both cold rooms: only the CF-01 part is blocked.
    split = {lot for lot, _ in good(excursion, "CF-01")} & {lot for lot, _ in good(excursion, "CF-02")}
    assert split, "precisa haver lote disponível nas duas câmaras"
    for lot_id in split:
        parts = [b for b in balances() if b["lotId"] == lot_id]
        status = {b["zoneCode"]: b["status"] for b in parts}
        assert status["CF-01"] == "QUARANTINE" and status["CF-02"] == "AVAILABLE", status


def test_06_end_of_the_excursion_releases_no_lot(excursion):
    sim("normal")
    closed = wait_until("excursão encerrada na telemetria",
                        lambda: [e for e in excursions("CF-01", "CLOSED") if e["excursionId"] == excursion["id"]],
                        timeout=150)[0]
    log(f"excursão encerrada; de volta à faixa desde {closed['backInRangeSince']}")
    wait_until("o estoque registrar o fim da excursão",
               lambda: all(h["excursion"]["ended"] for h in holds(excursion_id=excursion["id"])), timeout=60)
    current = holds(excursion_id=excursion["id"])
    assert current and all(h["status"] == "OPEN" for h in current), "o fim da excursão não pode liberar lote"
    assert {b["status"] for b in balances("CF-01") if stock_key(b) in good(excursion, "CF-01")} == {"QUARANTINE"}


def test_07_only_quality_can_decide(excursion):
    hold = holds(excursion_id=excursion["id"], status="OPEN")[0]
    justification = "Tentativa sem o perfil de qualidade."
    assert decide(hold["holdId"], "RELEASED", justification, user=None).status_code == 401
    assert decide(hold["holdId"], "RELEASED", justification, user="operador.demo").status_code == 403
    assert decide(hold["holdId"], "RELEASED", justification, user="gestor.demo").status_code == 403
    assert [h for h in holds(excursion_id=excursion["id"]) if h["holdId"] == hold["holdId"]][0]["status"] == "OPEN"


def test_08_decision_without_justification_is_refused(excursion):
    hold = holds(excursion_id=excursion["id"], status="OPEN")[0]
    for justification in (None, "", "   ", "curta"):
        r = decide(hold["holdId"], "RELEASED", justification)
        assert r.status_code == 400, (justification, r.status_code, r.text)
        assert "justificativa" in r.json()["error"]
    assert decide(hold["holdId"], "TALVEZ", "Justificativa suficiente.").status_code == 400
    assert [h for h in holds(excursion_id=excursion["id"]) if h["holdId"] == hold["holdId"]][0]["status"] == "OPEN"


def test_quality_releases_with_justification_once_and_the_decision_is_published(excursion):
    watch = EventWatch(INVENTORY_TOPIC)
    try:
        # A balance that was available before: one rejected earlier would stay rejected after this release.
        usable = good(excursion, "CF-01")
        hold = next(h for h in holds(excursion_id=excursion["id"], status="OPEN") if stock_key(h) in usable)
        text = "Leituras revisadas: produto dentro do limite de estabilidade informado pelo fabricante fictício."
        r = decide(hold["holdId"], "RELEASED", text)
        assert r.status_code == 200, r.text
        body = r.json()
        assert body["status"] == "RELEASED" and body["decision"]["decidedBy"]["name"] == "qualidade.demo"
        rec = watch.wait_for("QuarantineDecided", lambda e: e["type"] == "torre.inventory.quarantine.decided.v1"
                             and e["data"]["holdId"] == hold["holdId"])
        assert_matches_contract(rec["value"], rec["key"])
        assert rec["value"]["correlationid"] == excursion["id"]
        assert rec["value"]["data"]["justification"] == text
        assert decide(hold["holdId"], "REJECTED", "Segunda decisão sobre a mesma quarentena.").status_code == 409
        part = [b for b in balances("CF-01") if b["lotId"] == hold["lotId"] and b["positionCode"] == hold["positionCode"]][0]
        assert part["status"] == "AVAILABLE"
    finally:
        watch.close()


def excursion_opened_event(zone_code: str) -> dict:
    exc_id = str(uuid.uuid4())
    at = ago(0)
    return {
        "specversion": "1.0", "id": str(uuid.uuid4()), "type": "torre.telemetry.excursion.opened.v1",
        "source": "/torre/telemetry", "time": utc(at), "subject": zone_code, "correlationid": exc_id,
        "datacontenttype": "application/json",
        "data": {"excursionId": exc_id, "zoneCode": zone_code,
                 "profile": {"name": "demo", "minC": 15, "maxC": 30, "maxOutOfRangeSeconds": 60},
                 "firstOutOfRangeAt": utc(ago(61)), "openedAt": utc(at), "peakC": 31.5, "sensorIds": ["seca-s1"]},
    }


def test_04_the_same_message_three_times_has_a_single_effect():
    """Injected by the test: the same excursion.opened (same event id) published 3 times."""
    release_open_holds()
    ev = excursion_opened_event("SECA")
    assert_matches_contract(ev, "SECA")
    exc_id = ev["data"]["excursionId"]
    seca_stock = {stock_key(b) for b in balances("SECA") if b["onHand"] > 0}
    watch = EventWatch(INVENTORY_TOPIC)
    try:
        produce("telemetry.events.v1", "SECA", json.dumps(ev).encode(), times=3)
        watch.wait_for("QuarantineApplied", lambda e: e["type"] == "torre.inventory.quarantine.applied.v1"
                       and e["data"]["excursionId"] == exc_id)
        # A marker message after the 3 copies: once it is processed, the copies certainly were too.
        marker = excursion_opened_event("SECA")
        produce("telemetry.events.v1", "SECA", json.dumps(marker).encode())
        watch.wait_for("QuarantineApplied do marcador", lambda e: e["type"] == "torre.inventory.quarantine.applied.v1"
                       and e["data"]["excursionId"] == marker["data"]["excursionId"])
        applied = [r for r in watch.records if r["value"]["type"] == "torre.inventory.quarantine.applied.v1"
                   and r["value"]["data"]["excursionId"] == exc_id]
        assert len(applied) == 1, f"{len(applied)} eventos QuarantineApplied para a mesma mensagem"
        held = holds(excursion_id=exc_id)
        assert len(held) == len({(h["lotId"], h["positionCode"]) for h in held}) == len(seca_stock)
    finally:
        watch.close()
        release_open_holds()


def test_invalid_messages_go_to_the_dlq_and_consumption_goes_on():
    dlq = EventWatch("dlq.v1")
    watch = EventWatch(INVENTORY_TOPIC)
    try:
        bad = excursion_opened_event("SECA")
        del bad["data"]["sensorIds"]  # breaks the contract
        produce("telemetry.events.v1", "SECA", json.dumps(bad).encode())
        rec = dlq.wait_for("SCHEMA_INVALID na DLQ", lambda e: e["data"]["error"]["kind"] == "SCHEMA_INVALID"
                           and bad["id"].encode() in base64.b64decode(e["data"]["payloadBase64"]))
        assert rec["value"]["data"]["consumerGroup"] == "torre-inventory"
        assert_matches_contract(rec["value"], rec["key"])
        produce("telemetry.events.v1", "SECA", b'{"type": "torre.telemetry.excursion.opened.v1", ')
        good = excursion_opened_event("SECA")
        produce("telemetry.events.v1", "SECA", json.dumps(good).encode())
        watch.wait_for("o consumo seguiu depois das mensagens inválidas",
                       lambda e: e["type"] == "torre.inventory.quarantine.applied.v1"
                       and e["data"]["excursionId"] == good["data"]["excursionId"])
        assert not holds(excursion_id=bad["data"]["excursionId"]), "mensagem fora do contrato não pode ter efeito"
    finally:
        dlq.close()
        watch.close()
        release_open_holds()
