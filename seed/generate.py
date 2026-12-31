"""Deterministic generator for seed/warehouse.json (fictitious warehouse and yard).

Every name here is invented. Dates are stored as day offsets relative to load time,
so the demonstration works on any day. Run in a container:
    docker run --rm -v "$PWD/seed:/seed" -w /seed python:3.15.3-slim-trixie python generate.py
"""

import json
import uuid
from pathlib import Path

NAMESPACE = uuid.UUID("5d3c1f0e-7a2b-4c9d-8e1f-0a1b2c3d4e5f")


def stable_id(kind: str, key: str) -> str:
    return str(uuid.uuid5(NAMESPACE, f"{kind}:{key}"))


OWNERS = [
    {"id": "DEP-ALFA", "name": "Marketplace Exemplo Alfa (fictício)", "size": "LARGE"},
    {"id": "DEP-BETA", "name": "Distribuidora Exemplo Beta (fictícia)", "size": "MEDIUM"},
    {"id": "DEP-GAMA", "name": "Farmácia Exemplo Gama (fictícia)", "size": "SMALL"},
]

# Real municipalities of the state of Rio de Janeiro, with the official IBGE code.
# Source: https://servicodados.ibge.gov.br/api/v1/localidades/estados/RJ/municipios
# (consulted on 2026-12-23). Only the city is real; the order and the customer are not.
DESTINATION_CITIES = [
    ("Niterói", 3303302), ("São Gonçalo", 3304904), ("Duque de Caxias", 3301702),
    ("Nova Iguaçu", 3303500), ("São João de Meriti", 3305109), ("Belford Roxo", 3300456),
    ("Petrópolis", 3303906), ("Volta Redonda", 3306305), ("Campos dos Goytacazes", 3301009),
    ("Macaé", 3302403), ("Cabo Frio", 3300704), ("Itaboraí", 3301900),
    ("Magé", 3302502), ("Teresópolis", 3305802), ("Resende", 3304201),
]

STORAGE_CONDITIONS = [
    {"code": "REFRIGERATED_2_8", "name": "Refrigerado 2 °C a 8 °C", "minC": 2, "maxC": 8},
    {"code": "AMBIENT_15_30", "name": "Ambiente 15 °C a 30 °C", "minC": 15, "maxC": 30},
]

ZONES = [
    {
        "code": "CF-01", "name": "Câmara fria 01", "storageCondition": "REFRIGERATED_2_8",
        "profiles": {
            "padrao": {"minC": 2, "maxC": 8, "maxOutOfRangeSeconds": 300, "noSignalAfterSeconds": 120},
            "demo": {"minC": 2, "maxC": 8, "maxOutOfRangeSeconds": 30, "noSignalAfterSeconds": 20},
        },
        "divergenceLimitC": 1.5, "nominalC": 5.0,
    },
    {
        "code": "CF-02", "name": "Câmara fria 02", "storageCondition": "REFRIGERATED_2_8",
        "profiles": {
            "padrao": {"minC": 2, "maxC": 8, "maxOutOfRangeSeconds": 300, "noSignalAfterSeconds": 120},
            "demo": {"minC": 2, "maxC": 8, "maxOutOfRangeSeconds": 30, "noSignalAfterSeconds": 20},
        },
        "divergenceLimitC": 1.5, "nominalC": 4.6,
    },
    {
        "code": "SECA", "name": "Área seca", "storageCondition": "AMBIENT_15_30",
        "profiles": {
            "padrao": {"minC": 15, "maxC": 30, "maxOutOfRangeSeconds": 900, "noSignalAfterSeconds": 120},
            "demo": {"minC": 15, "maxC": 30, "maxOutOfRangeSeconds": 60, "noSignalAfterSeconds": 20},
        },
        "divergenceLimitC": 2.5, "nominalC": 23.0,
    },
]

# Sensor ids match the MQTT usernames in compose.yaml. cf02-s2 has an expired calibration on purpose.
SENSORS = [
    {"id": "cf01-s1", "zoneCode": "CF-01", "calibrationDueInDays": 180},
    {"id": "cf01-s2", "zoneCode": "CF-01", "calibrationDueInDays": 240},
    {"id": "cf02-s1", "zoneCode": "CF-02", "calibrationDueInDays": 120},
    {"id": "cf02-s2", "zoneCode": "CF-02", "calibrationDueInDays": -10},
    {"id": "seca-s1", "zoneCode": "SECA", "calibrationDueInDays": 300},
    {"id": "seca-s2", "zoneCode": "SECA", "calibrationDueInDays": 90},
]

# Dock 1 opens to the refrigerated antechamber. readerId is the MQTT username of the dock's vehicle reader.
DOCKS = [{"code": f"DOCA-0{i}", "name": f"Doca {i}", "refrigerated": i == 1, "readerId": f"doca-0{i}"}
         for i in (1, 2, 3)]

# Capacity is what the law uses to calculate the waiting time. The minutes are demonstration parameters.
VEHICLE_TYPES = [
    {"code": "VUC", "name": "VUC", "capacityKg": 3_000, "operationMinutes": 30},
    {"code": "TOCO", "name": "Toco", "capacityKg": 6_000, "operationMinutes": 45},
    {"code": "TRUCK", "name": "Truck", "capacityKg": 14_000, "operationMinutes": 60},
    {"code": "CARRETA", "name": "Carreta", "capacityKg": 30_000, "operationMinutes": 90},
    {"code": "BITREM", "name": "Bitrem", "capacityKg": 38_000, "operationMinutes": 120},
]

CARRIERS = [
    {"code": "TRN-01", "name": "Transportes Exemplo Norte (fictícia)"},
    {"code": "TRN-02", "name": "Transportes Exemplo Sul (fictícia)"},
    {"code": "TRN-03", "name": "Transportes Exemplo Litoral (fictícia)"},
]

# Real legal rule: Lei 11.442/2007, art. 11, §§ 5 to 8. ANTT publishes the amount per tonne-hour, corrected
# every year by the INPC. Each amount keeps its date: a stay uses the rule in force on its arrival.
# Sources, consulted on 2026-12-31:
#   https://www2.camara.leg.br/legin/fed/lei/2007/lei-11442-5-janeiro-2007-549026-normaatualizada-pl.pdf
#   https://www.gov.br/antt/pt-br/assuntos/cargas/carga-descarga/sei_41736493_nota_tecnica___antt_4102.pdf
WAITING_RULES = [
    {"validFrom": "2025-04-14", "freeMinutes": 300, "centsPerTonneHour": 241,
     "source": "Lei 11.442/2007, art. 11, §§ 5 a 8; valor da ANTT (Nota Técnica 3335/2025)"},
    {"validFrom": "2026-04-14", "freeMinutes": 300, "centsPerTonneHour": 250,
     "source": "Lei 11.442/2007, art. 11, §§ 5 a 8; valor da ANTT (Nota Técnica 4102/2026)"},
]

# Fleet of the simulator, in order of arrival: type, refrigerated cargo, carrier, what it comes to do and for
# which owner. The code belongs to the site: no plate, driver or document anywhere.
VEHICLES = [
    ("CARRETA", False, 1, "UNLOAD", "DEP-ALFA"), ("TRUCK", True, 2, "LOAD", "DEP-ALFA"),
    ("BITREM", False, 3, "UNLOAD", "DEP-BETA"), ("TOCO", False, 2, "LOAD", "DEP-BETA"),
    ("CARRETA", True, 1, "UNLOAD", "DEP-GAMA"), ("VUC", False, 3, "LOAD", "DEP-GAMA"),
    ("TRUCK", False, 1, "UNLOAD", "DEP-ALFA"), ("TOCO", True, 3, "LOAD", "DEP-BETA"),
    ("CARRETA", False, 2, "UNLOAD", "DEP-GAMA"), ("VUC", True, 1, "LOAD", "DEP-GAMA"),
    ("BITREM", False, 2, "UNLOAD", "DEP-ALFA"), ("TRUCK", False, 3, "LOAD", "DEP-ALFA"),
]

YARD = {
    "gates": [{"id": "portaria-01", "name": "Portaria principal"}],
    "vehicleTypes": VEHICLE_TYPES,
    "carriers": CARRIERS,
    "waitingRules": WAITING_RULES,
    # Demonstration parameters, in yard minutes.
    "policy": {"warnBeforeMinutes": 60, "costHorizonMinutes": 60, "refusalCooldownMinutes": 30, "callOverdueMinutes": 20},
}

# How long somebody has to take an occurrence, in real time: people do not run on the fast clock. The
# demonstration profile is shorter, to fit in a scene. A notice has no deadline.
ALERTS = {
    "horizonMinutes": 120,
    "profiles": {
        "padrao": {"acknowledgeSeconds": {"CRITICAL": 600, "ATTENTION": 1800}},
        "demo": {"acknowledgeSeconds": {"CRITICAL": 60, "ATTENTION": 180}},
    },
    "slow": {"minSamples": 8, "deviations": 3},
}

PRODUCTS = [
    # sku, invented name, presentation, unit, storage condition, lot prefix, lots
    ("RF-CRIO-10", "Crionavax", "frasco 10 doses", "FR", "REFRIGERATED_2_8", "CRV", 4),
    ("RF-INSU-03", "Glicoternal 100 UI/mL", "caneta 3 mL", "UN", "REFRIGERATED_2_8", "GLT", 4),
    ("RF-HEMO-05", "Hemofrin 5.000 UI", "ampola", "AM", "REFRIGERATED_2_8", "HMF", 4),
    ("RF-DERM-02", "Dermoquil", "seringa 2 mL", "UN", "REFRIGERATED_2_8", "DMQ", 4),
    ("RF-OFTA-05", "Oftalvene colírio", "frasco 5 mL", "FR", "REFRIGERATED_2_8", "OFV", 4),
    ("RF-SERU-20", "Serumtrix", "frasco 20 mL", "FR", "REFRIGERATED_2_8", "SRX", 4),
    ("AM-DOLO-500", "Dolorine 500 mg", "caixa 20 comprimidos", "CX", "AMBIENT_15_30", "DLR", 3),
    ("AM-GAST-20", "Gastrovel 20 mg", "caixa 28 cápsulas", "CX", "AMBIENT_15_30", "GSV", 3),
    ("AM-TOSS-120", "Tossiquel xarope", "frasco 120 mL", "FR", "AMBIENT_15_30", "TSQ", 3),
    ("AM-VITC-1G", "Vitrazine C 1 g", "tubo 10 efervescentes", "TB", "AMBIENT_15_30", "VTZ", 3),
    ("AM-ALER-10", "Alergozan 10 mg", "caixa 12 comprimidos", "CX", "AMBIENT_15_30", "ALZ", 2),
    ("AM-HIDR-500", "Hidralen solução oral", "frasco 500 mL", "FR", "AMBIENT_15_30", "HDL", 2),
]

EXPIRY_CYCLE = [20, 45, 75, 120, 200, 300, 420, 540, 720]


def positions_for(zone: str, aisles: str, bays: int, levels: int) -> list[dict]:
    out = []
    for aisle in aisles:
        for bay in range(1, bays + 1):
            for level in range(1, levels + 1):
                out.append({
                    "code": f"{zone}-{aisle}-{bay:02d}-{level}",
                    "zoneCode": zone, "aisle": aisle, "bay": bay, "level": level,
                })
    return out


def build() -> dict:
    positions = (
        positions_for("CF-01", "A", 4, 2)
        + positions_for("CF-02", "A", 4, 2)
        + positions_for("SECA", "AB", 4, 2)
    )
    cold = {"CF-01": [p["code"] for p in positions if p["zoneCode"] == "CF-01"],
            "CF-02": [p["code"] for p in positions if p["zoneCode"] == "CF-02"]}
    dry = [p["code"] for p in positions if p["zoneCode"] == "SECA"]

    products, lots, stock = [], [], []
    lot_seq = 0
    cold_slot = 0
    dry_slot = 0
    expired_done = {"REFRIGERATED_2_8": False, "AMBIENT_15_30": False}

    for idx, (sku, name, presentation, unit, condition, prefix, n_lots) in enumerate(PRODUCTS):
        products.append({"sku": sku, "name": name, "presentation": presentation,
                         "unit": unit, "storageCondition": condition})
        for k in range(n_lots):
            lot_seq += 1
            number = f"{prefix}-2026-{lot_seq:03d}"
            owner = OWNERS[(idx + k) % len(OWNERS)]["id"]
            expires = EXPIRY_CYCLE[(idx * 2 + k) % len(EXPIRY_CYCLE)]
            # Exactly one expired lot per storage condition (status EXPIRED at load time).
            if not expired_done[condition] and k == n_lots - 1:
                expires = -15
                expired_done[condition] = True
            lot = {
                "id": stable_id("lot", number), "number": number, "productSku": sku,
                "ownerId": owner, "manufacturedDaysAgo": 400 - expires // 3 if expires > 0 else 700,
                "expiresInDays": expires,
            }
            lots.append(lot)
            qty = 60 + ((lot_seq * 37) % 9) * 20
            if condition == "REFRIGERATED_2_8":
                # Alternate chambers; every 8th lot is split across BOTH chambers (acceptance test 11).
                zone = "CF-01" if cold_slot % 2 == 0 else "CF-02"
                pos = cold[zone][(cold_slot // 2) % len(cold[zone])]
                if lot_seq % 8 == 1:
                    other = "CF-02" if zone == "CF-01" else "CF-01"
                    other_pos = cold[other][(cold_slot // 2 + 3) % len(cold[other])]
                    stock.append({"lotNumber": number, "positionCode": pos, "quantity": qty // 2})
                    stock.append({"lotNumber": number, "positionCode": other_pos, "quantity": qty - qty // 2})
                else:
                    stock.append({"lotNumber": number, "positionCode": pos, "quantity": qty})
                cold_slot += 1
            else:
                stock.append({"lotNumber": number, "positionCode": dry[dry_slot % len(dry)], "quantity": qty})
                dry_slot += 1

    orders = build_orders(lots, stock)
    return {
        "meta": {
            "description": "Galpão fictício para a demonstração da TORRE. Nenhum nome corresponde a empresa, marca ou pessoa real.",
            "version": 1,
            "dates": "Deslocamentos em dias relativos ao momento da carga (expiresInDays, manufacturedDaysAgo, calibrationDueInDays).",
            "publicData": "Cidades de destino são municípios reais do RJ com código do IBGE (servicodados.ibge.gov.br, consulta em 2026-12-23). A regra de tempo de espera é a da Lei 11.442/2007, com o valor publicado pela ANTT (consulta em 2026-12-31). Pedidos, clientes, veículos e transportadoras continuam fictícios.",
            "parameters": "Faixas e tempos das zonas são parâmetros de demonstração, não limites regulatórios.",
        },
        "site": {"code": "RJ-01", "name": "Centro de Distribuição Demonstração Rio (fictício)",
                 "city": "Rio de Janeiro", "state": "RJ", "timezone": "America/Sao_Paulo"},
        "owners": OWNERS,
        "storageConditions": STORAGE_CONDITIONS,
        "zones": ZONES,
        "sensors": SENSORS,
        "docks": DOCKS,
        "yard": {**YARD, "vehicles": build_vehicles(orders)},
        "alerts": ALERTS,
        "positions": positions,
        "products": products,
        "lots": lots,
        "stock": stock,
        "orders": orders,
    }


def build_orders(lots: list[dict], stock: list[dict]) -> list[dict]:
    """15 orders (5 per owner). Requested quantities stay well within each owner's non-expired stock."""
    available: dict[tuple[str, str], int] = {}
    qty_by_lot: dict[str, int] = {}
    for s in stock:
        qty_by_lot[s["lotNumber"]] = qty_by_lot.get(s["lotNumber"], 0) + s["quantity"]
    for lot in lots:
        if lot["expiresInDays"] <= 0:
            continue
        key = (lot["ownerId"], lot["productSku"])
        available[key] = available.get(key, 0) + qty_by_lot[lot["number"]]

    orders = []
    seq = 100
    for owner in OWNERS:
        skus = sorted(sku for (o, sku) in available if o == owner["id"])
        # Refrigerated first, so that cold-chain orders exist for the scene.
        skus.sort(key=lambda s: (not s.startswith("RF-"), s))
        for i in range(5):
            seq += 1
            # The fifth order of each owner is of ambient products, for a dry truck and a dry dock.
            shelf = [s for s in skus if s.startswith("AM-")] if i == 4 else skus
            picked = [shelf[(i + j) % len(shelf)] for j in range(1 + i % 3)]
            lines = []
            for sku in dict.fromkeys(picked):
                want = 5 + (seq * 7) % 21
                want = min(want, available[(owner["id"], sku)] // 6)
                if want > 0:
                    lines.append({"productSku": sku, "quantity": want})
            orders.append({
                "id": stable_id("order", f"PED-{seq:06d}"),
                "number": f"PED-{seq:06d}", "ownerId": owner["id"],
                "destination": {
                    "city": DESTINATION_CITIES[seq - 101][0], "state": "RJ",
                    "ibgeCode": DESTINATION_CITIES[seq - 101][1],
                },
                # Planned dock: the refrigerated one when any product of the order is refrigerated.
                "dockCode": "DOCA-01" if any(line["productSku"].startswith("RF-") for line in lines) else f"DOCA-0{2 + seq % 2}",
                "lines": lines,
            })
    return orders


def build_vehicles(orders: list[dict]) -> list[dict]:
    """Each truck that comes to load has an order of the same owner and of the same kind of cargo."""
    def cold(order: dict) -> bool:
        return any(line["productSku"].startswith("RF-") for line in order["lines"])

    free = list(orders)
    out = []
    for i, (kind, refrigerated, carrier, operation, owner) in enumerate(VEHICLES):
        order = None
        if operation == "LOAD":
            order = next(o for o in free if o["ownerId"] == owner and cold(o) == refrigerated)
            free.remove(order)
        out.append({"code": f"CAM-{101 + i}", "type": kind, "refrigerated": refrigerated, "carrierCode": f"TRN-0{carrier}",
                    "operation": operation, "ownerId": owner, "orderNumber": order["number"] if order else None})
    return out


if __name__ == "__main__":
    out = Path(__file__).with_name("warehouse.json")
    out.write_text(json.dumps(build(), ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"wrote {out}")
