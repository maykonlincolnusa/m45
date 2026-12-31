"""Contract tests: every example validates against the envelope and its type schema,
and the rules the contracts promise are enforced by the schemas themselves."""

import copy
import json

import pytest
from jsonschema import Draft202012Validator
from referencing import Registry, Resource
from referencing.jsonschema import DRAFT202012

from conftest import CONTRACTS

pytestmark = pytest.mark.static

EVENTS = CONTRACTS / "events"
BASE = "https://torre.example/contracts/events/"


def _registry() -> Registry:
    resources = []
    for path in sorted(EVENTS.glob("*.schema.json")):
        doc = json.loads(path.read_text(encoding="utf-8"))
        assert doc["$id"] == BASE + path.name, f"$id de {path.name} não bate com o nome do arquivo"
        resources.append((doc["$id"], Resource.from_contents(doc, default_specification=DRAFT202012)))
    return Registry().with_resources(resources)


REGISTRY = _registry()


def validator_for(ref: str) -> Draft202012Validator:
    return Draft202012Validator({"$ref": BASE + ref}, registry=REGISTRY)


ENVELOPE = validator_for("envelope.v1.schema.json")


def load_examples() -> list[tuple[str, dict]]:
    out = []
    for path in sorted((EVENTS / "examples").glob("*.json")):
        topic = path.stem
        for event in json.loads(path.read_text(encoding="utf-8")):
            out.append((topic, event))
    return out


EXAMPLES = load_examples()


def entry(catalog: dict, event_type: str) -> dict:
    matches = [t for t in catalog["types"] if t["type"] == event_type]
    assert len(matches) == 1, f"tipo {event_type} ausente ou duplicado no catálogo"
    return matches[0]


def dig(data: dict, dotted: str):
    for part in dotted.split("."):
        data = data[part]
    return data


def errors(validator: Draft202012Validator, instance) -> list[str]:
    return [f"{'/'.join(map(str, e.absolute_path))}: {e.message}" for e in validator.iter_errors(instance)]


def test_all_schemas_are_valid_draft_2020_12():
    for path in sorted(EVENTS.glob("*.schema.json")):
        Draft202012Validator.check_schema(json.loads(path.read_text(encoding="utf-8")))


def test_one_topic_per_domain_and_room_left_in_event_hubs(catalog):
    assert catalog["topics"] == [
        "telemetry.events.v1", "inventory.events.v1", "orders.events.v1", "yard.events.v1", "alerts.events.v1", "audit.actions.v1", "dlq.v1",
    ]
    assert len(catalog["topics"]) <= 10, "limite de tópicos por namespace do Event Hubs Standard (decisão 0023)"
    assert {t["topic"] for t in catalog["types"]} <= set(catalog["topics"])


def test_every_catalog_type_has_an_example_and_vice_versa(catalog):
    in_catalog = {t["type"] for t in catalog["types"]}
    in_examples = {e["type"] for _, e in EXAMPLES}
    assert in_catalog == in_examples


@pytest.mark.parametrize("topic,event", EXAMPLES, ids=[e["type"] for _, e in EXAMPLES])
def test_example_is_valid(catalog, topic, event):
    assert errors(ENVELOPE, event) == []
    meta = entry(catalog, event["type"])
    assert meta["topic"] == topic, "exemplo no arquivo do tópico errado"
    if meta["source"] is not None:
        assert event["source"] == meta["source"]
    assert errors(validator_for(meta["schema"]), event["data"]) == []
    # The subject is the partition key and must equal the declared data field.
    assert event["subject"] == dig(event["data"], meta["subjectField"])


def _example(event_type: str) -> dict:
    return copy.deepcopy(next(e for _, e in EXAMPLES if e["type"] == event_type))


def _data_errors(catalog, event) -> list[str]:
    return errors(validator_for(entry(catalog, event["type"])["schema"]), event["data"])


def test_envelope_rejects_unknown_attribute_and_missing_correlationid():
    event = _example("torre.telemetry.excursion.opened.v1")
    event["extra"] = "x"
    assert errors(ENVELOPE, event)
    event = _example("torre.telemetry.excursion.opened.v1")
    del event["correlationid"]
    assert errors(ENVELOPE, event)


def test_missing_sensor_reading_can_never_look_normal(catalog):
    """NO_SIGNAL with a temperature value is rejected by the contract itself."""
    event = _example("torre.telemetry.zone.snapshot.v1")
    no_signal = next(s for s in event["data"]["sensors"] if s["status"] == "NO_SIGNAL")
    no_signal["celsius"] = 5.0
    assert _data_errors(catalog, event)


def test_blocked_order_requires_a_reason(catalog):
    event = _example("torre.orders.order.status.changed.v1")
    event["data"]["reason"] = None
    assert _data_errors(catalog, event)


def test_quality_decision_requires_justification(catalog):
    event = _example("torre.inventory.quarantine.decided.v1")
    event["data"]["justification"] = "ok"
    assert _data_errors(catalog, event)
    del event["data"]["justification"]
    assert _data_errors(catalog, event)


def test_movement_with_zero_quantity_is_rejected(catalog):
    event = _example("torre.inventory.movement.recorded.v1")
    event["data"]["quantityDelta"] = 0
    assert _data_errors(catalog, event)


def test_a_plate_or_a_driver_does_not_fit_the_yard_contract(catalog):
    """A plate can identify a person: the vehicle has a code of the site, and there is no field for people."""
    event = _example("torre.yard.visit.status.changed.v1")
    for plate in ("ABC1D23", "ABC-1234", "CAM-ABC1D23"):
        event["data"]["vehicleCode"] = plate
        assert _data_errors(catalog, event), plate
    event = _example("torre.yard.visit.status.changed.v1")
    event["data"]["driverName"] = "x"
    assert _data_errors(catalog, event)


def test_only_a_person_approves_or_refuses_a_suggestion(catalog):
    event = _example("torre.yard.suggestion.decided.v1")
    service = {"kind": "system", "id": "yard", "name": "yard"}
    for decision, by, ok in [("APPROVED", None, True), ("APPROVED", service, False), ("REFUSED", service, False),
                             ("EXPIRED", service, True), ("EXPIRED", None, False)]:
        changed = copy.deepcopy(event)
        changed["data"]["decision"] = decision
        changed["data"]["decidedBy"] = by or event["data"]["decidedBy"]
        assert (_data_errors(catalog, changed) == []) == ok, (decision, by)


def test_nothing_is_due_inside_the_legal_limit(catalog):
    """The contract refuses an amount without an hour past the limit, in either reading of the law."""
    event = _example("torre.yard.visit.status.changed.v1")
    for field in ("excessCents", "fromArrivalCents", "fromArrivalHours"):
        changed = copy.deepcopy(event)
        changed["data"]["wait"][field] = 1
        assert _data_errors(catalog, changed), field


def test_timestamps_must_be_utc(catalog):
    event = _example("torre.telemetry.excursion.opened.v1")
    event["time"] = "2026-12-23T10:05:30-03:00"
    assert errors(ENVELOPE, event)
