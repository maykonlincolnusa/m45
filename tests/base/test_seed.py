"""Seed tests: the fictitious warehouse matches the specification and the business rules."""

import json
from collections import Counter, defaultdict

import pytest
from jsonschema import Draft202012Validator

from conftest import CONTRACTS

pytestmark = pytest.mark.static

COMMON = json.loads((CONTRACTS / "events" / "common.v1.schema.json").read_text(encoding="utf-8"))["$defs"]


def matches(defn: str, value) -> bool:
    return Draft202012Validator(COMMON[defn]).is_valid(value)


def test_counts_match_specification(seed):
    assert seed["site"]["city"] == "Rio de Janeiro"
    assert [z["code"] for z in seed["zones"]] == ["CF-01", "CF-02", "SECA"]
    assert len(seed["sensors"]) == 6
    assert Counter(s["zoneCode"] for s in seed["sensors"]) == {"CF-01": 2, "CF-02": 2, "SECA": 2}
    assert len(seed["docks"]) == 3
    assert len(seed["products"]) == 12
    assert 35 <= len(seed["lots"]) <= 45
    assert len(seed["orders"]) == 15
    assert len(seed["owners"]) == 3


def test_everything_is_marked_fictitious(seed):
    assert "fictício" in seed["meta"]["description"]
    assert "fictício" in seed["site"]["name"]
    for named in seed["owners"] + seed["yard"]["carriers"]:
        assert "fictíci" in named["name"], named["name"]
    assert "IBGE" in seed["meta"]["publicData"]
    assert "Lei 11.442/2007" in seed["meta"]["publicData"]


def test_destinations_are_real_municipalities_with_ibge_code(seed):
    cities = set()
    for order in seed["orders"]:
        dest = order["destination"]
        assert dest["state"] == "RJ"
        # IBGE municipality codes for RJ are 7 digits starting with 33.
        assert 3300000 < dest["ibgeCode"] < 3400000, dest
        cities.add(dest["city"])
    assert len(cities) == len(seed["orders"])


def test_owners_have_different_sizes(seed):
    assert {o["size"] for o in seed["owners"]} == {"LARGE", "MEDIUM", "SMALL"}


def test_cold_zone_profiles_follow_the_demo_parameters(seed):
    for zone in seed["zones"]:
        if zone["code"].startswith("CF-"):
            padrao, demo = zone["profiles"]["padrao"], zone["profiles"]["demo"]
            assert (padrao["minC"], padrao["maxC"], padrao["maxOutOfRangeSeconds"]) == (2, 8, 300)
            assert (demo["minC"], demo["maxC"], demo["maxOutOfRangeSeconds"]) == (2, 8, 30)
        for profile in zone["profiles"].values():
            assert profile["noSignalAfterSeconds"] > 0


def test_identifiers_match_the_event_contracts(seed):
    for owner in seed["owners"]:
        assert matches("ownerId", owner["id"])
    for pos in seed["positions"]:
        assert matches("positionCode", pos["code"])
        assert pos["code"] == f'{pos["zoneCode"]}-{pos["aisle"]}-{pos["bay"]:02d}-{pos["level"]}'
    for product in seed["products"]:
        assert matches("productSku", product["sku"])
    for sensor in seed["sensors"]:
        assert matches("sensorId", sensor["id"])
    for order in seed["orders"]:
        assert matches("orderNumber", order["number"])
        assert matches("dockCode", order["dockCode"])
    assert len({p["code"] for p in seed["positions"]}) == len(seed["positions"])
    assert len({lot["number"] for lot in seed["lots"]}) == len(seed["lots"])


def test_waiting_rule_is_the_one_published_and_dated(seed):
    """Lei 11.442/2007, art. 11, § 5, with the amounts of ANTT's technical notes 3335/2025 and 4102/2026."""
    rules = {r["validFrom"]: r for r in seed["yard"]["waitingRules"]}
    assert {d: (r["freeMinutes"], r["centsPerTonneHour"]) for d, r in rules.items()} == {
        "2025-04-14": (300, 241), "2026-04-14": (300, 250)}
    assert all("Lei 11.442/2007" in r["source"] and "ANTT" in r["source"] for r in rules.values())


def test_yard_is_consistent(seed):
    yard = seed["yard"]
    types = {t["code"]: t for t in yard["vehicleTypes"]}
    carriers = {c["code"] for c in yard["carriers"]}
    assert len(types) == len(yard["vehicleTypes"]) and all(matches("vehicleType", t) for t in types)
    assert all(matches("carrierCode", c) for c in carriers)
    codes = [v["code"] for v in yard["vehicles"]]
    assert len(set(codes)) == len(codes) and all(matches("vehicleCode", c) for c in codes)
    for v in yard["vehicles"]:
        assert v["type"] in types and v["carrierCode"] in carriers
        # No plate, driver or document: only what the yard needs.
        assert set(v) == {"code", "type", "refrigerated", "carrierCode", "operation", "ownerId", "orderNumber"}
    # Every operation fits inside the legal waiting time, or the warning would never be useful.
    for t in types.values():
        assert t["operationMinutes"] + yard["policy"]["warnBeforeMinutes"] < 300, t
    readers = [d["readerId"] for d in seed["docks"]] + [g["id"] for g in yard["gates"]]
    assert len(set(readers)) == len(readers) and all(matches("sensorId", r) for r in readers)
    assert not set(readers) & {s["id"] for s in seed["sensors"]}, "leitor e sensor com a mesma credencial"


def test_every_order_has_a_truck_and_a_dock_that_can_take_it(seed):
    """A refrigerated order needs a refrigerated truck and is planned for a refrigerated dock."""
    cold_docks = {d["code"] for d in seed["docks"] if d["refrigerated"]}
    cold_products = {p["sku"] for p in seed["products"] if p["storageCondition"].startswith("REFRIGERATED")}
    assert cold_docks and len(cold_docks) < len(seed["docks"])
    cold = {o["number"]: any(line["productSku"] in cold_products for line in o["lines"]) for o in seed["orders"]}
    assert set(cold.values()) == {True, False}, "faltam pedidos refrigerados ou secos"
    for o in seed["orders"]:
        assert (o["dockCode"] in cold_docks) == cold[o["number"]], o["number"]
    owner = {o["number"]: o["ownerId"] for o in seed["orders"]}
    loading = [v for v in seed["yard"]["vehicles"] if v["operation"] == "LOAD"]
    assert loading and len({v["orderNumber"] for v in loading}) == len(loading), "dois caminhões para o mesmo pedido"
    for v in seed["yard"]["vehicles"]:
        assert v["operation"] in ("LOAD", "UNLOAD")
        assert (v["orderNumber"] is not None) == (v["operation"] == "LOAD"), v
        if v["orderNumber"]:
            assert owner[v["orderNumber"]] == v["ownerId"] and cold[v["orderNumber"]] == v["refrigerated"], v


def test_products_only_stored_in_compatible_zones(seed):
    """Refrigerated product never addressed in the dry zone (rule as data: storage condition)."""
    zone_condition = {z["code"]: z["storageCondition"] for z in seed["zones"]}
    position_zone = {p["code"]: p["zoneCode"] for p in seed["positions"]}
    product_condition = {p["sku"]: p["storageCondition"] for p in seed["products"]}
    lot_product = {lot["number"]: lot["productSku"] for lot in seed["lots"]}
    for row in seed["stock"]:
        zone = position_zone[row["positionCode"]]
        assert zone_condition[zone] == product_condition[lot_product[row["lotNumber"]]], row


def test_stock_rows_are_positive_and_reference_known_lots(seed):
    lots = {lot["number"] for lot in seed["lots"]}
    for row in seed["stock"]:
        assert row["quantity"] > 0
        assert row["lotNumber"] in lots
    assert {row["lotNumber"] for row in seed["stock"]} == lots


def test_some_lot_is_stored_in_both_cold_chambers(seed):
    """Needed by acceptance test 11: the same lot in another chamber stays available."""
    zones = defaultdict(set)
    for row in seed["stock"]:
        zones[row["lotNumber"]].add(row["positionCode"][:5])
    assert any({"CF-01", "CF-02"} <= z for z in zones.values())


def test_varied_expiry_and_flagged_sensor(seed):
    expiries = [lot["expiresInDays"] for lot in seed["lots"]]
    assert min(expiries) < 0 < max(expiries)
    assert len(set(expiries)) >= 6
    assert any(s["calibrationDueInDays"] < 0 for s in seed["sensors"])


def fefo_allocate(seed) -> dict[str, list[tuple[str, str, int]]]:
    """Sequential FEFO allocation of all orders; returns order -> [(lot, position, qty)]."""
    lots = {lot["number"]: lot for lot in seed["lots"]}
    balance = {(r["lotNumber"], r["positionCode"]): r["quantity"] for r in seed["stock"]}
    allocations = {}
    for order in seed["orders"]:
        allocations[order["number"]] = []
        for line in order["lines"]:
            need = line["quantity"]
            candidates = sorted(
                (k for k in balance
                 if lots[k[0]]["productSku"] == line["productSku"]
                 and lots[k[0]]["ownerId"] == order["ownerId"]
                 and lots[k[0]]["expiresInDays"] > 0
                 and balance[k] > 0),
                key=lambda k: (lots[k[0]]["expiresInDays"], k[1], k[0]),
            )
            for key in candidates:
                take = min(need, balance[key])
                balance[key] -= take
                need -= take
                allocations[order["number"]].append((key[0], key[1], take))
                if need == 0:
                    break
            assert need == 0, f"{order['number']}: saldo insuficiente de {line['productSku']}"
    return allocations


def test_all_orders_can_be_served_by_fefo_with_own_stock(seed):
    fefo_allocate(seed)


def test_scene_has_orders_drawing_from_cf01_for_several_owners(seed):
    allocations = fefo_allocate(seed)
    owner_of = {o["number"]: o["ownerId"] for o in seed["orders"]}
    touching = [n for n, a in allocations.items() if any(pos.startswith("CF-01") for _, pos, _ in a)]
    assert len(touching) >= 3
    assert len({owner_of[n] for n in touching}) >= 2
