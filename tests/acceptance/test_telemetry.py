"""Acceptance tests of the telemetry (Etapa 2), against the running stack with the `demo` profile
(cold rooms 2–8 °C, 30 s out of range to open, NO_SIGNAL after 20 s without readings).

Spec acceptance tests covered here: 2 (short spike does not open) and 3 (sensor off is NO_SIGNAL,
never normal). Also: cooling failure opens and closes, events follow the contract, isolated reading,
duplicate, late/out-of-order reading and a forged payload."""

import time
import uuid
from datetime import timedelta

import pytest

from helpers import (EventWatch, ago, assert_matches_contract, excursions, log, make_zone_quiet,
                     parse_ts, publish_as_sensor, reading, sim, stats, telemetry_db, wait_until, zone,
                     zones)

pytestmark = pytest.mark.acceptance

TOPIC = "telemetry.events.v1"


@pytest.fixture(scope="module", autouse=True)
def demo_profile():
    z = zones()
    if z["CF-01"]["profile"]["name"] != "demo":
        pytest.fail("os testes de aceite usam o perfil demo: TELEMETRY_PROFILE=demo no .env")
    yield
    sim("normal")


def test_02_short_door_open_spike_does_not_open_an_excursion():
    make_zone_quiet("CF-01")
    before = {e["excursionId"] for e in excursions("CF-01")}
    sim("door-open", "CF-01")
    saw_out_of_range = False
    statuses = []
    deadline = time.monotonic() + 75  # spike (~12 s) plus more than twice the 30 s threshold
    while time.monotonic() < deadline:
        z = zone("CF-01")
        statuses.append(z["status"])
        saw_out_of_range |= z["status"] == "OUT_OF_RANGE"
        assert z["status"] != "EXCURSION", "o pico curto abriu excursão"
        time.sleep(1)
    after = {e["excursionId"] for e in excursions("CF-01")}
    log(f"situações vistas em CF-01: {sorted(set(statuses))}")
    assert saw_out_of_range, "o pico não saiu da faixa: o teste não provaria nada"
    assert after == before, "uma excursão foi criada pelo pico curto"


def test_cooling_failure_opens_an_excursion_with_a_contract_valid_event_and_closes_only_after_recovery():
    make_zone_quiet("CF-01")
    watch = EventWatch(TOPIC)
    try:
        t0 = ago(0)
        sim("cooling-failure", "CF-01")
        opened = wait_until("excursão aberta em CF-01", lambda: excursions("CF-01", "OPEN"), timeout=150)[0]
        log(f"excursão {opened['excursionId']} aberta; primeira leitura fora: {opened['firstOutOfRangeAt']}")
        first_out, opened_at = parse_ts(opened["firstOutOfRangeAt"]), parse_ts(opened["openedAt"])
        assert first_out >= t0 - timedelta(seconds=2)
        # Opens after the configured 30 s out of range (not before), with a margin for readings every 2 s.
        assert timedelta(seconds=29) <= opened_at - first_out <= timedelta(seconds=40), opened_at - first_out
        assert opened["peakC"] > 8

        rec = watch.wait_for("excursion.opened", lambda e: e["type"] == "torre.telemetry.excursion.opened.v1"
                             and e["data"]["excursionId"] == opened["excursionId"])
        ev = rec["value"]
        assert_matches_contract(ev, key=rec["key"])
        assert ev["correlationid"] == opened["excursionId"], "o correlationid nasce na excursão"
        assert ev["subject"] == "CF-01"
        assert ev["data"]["profile"] == {"name": "demo", "minC": 2, "maxC": 8, "maxOutOfRangeSeconds": 30}

        snap = watch.wait_for("snapshot com EXCURSION", lambda e: e["type"] == "torre.telemetry.zone.snapshot.v1"
                              and e["subject"] == "CF-01" and e["data"]["status"] == "EXCURSION")
        assert_matches_contract(snap["value"], key=snap["key"])
        assert snap["value"]["data"]["openExcursionId"] == opened["excursionId"]

        # Only one excursion per zone, however long the failure lasts.
        time.sleep(5)
        assert len(excursions("CF-01", "OPEN")) == 1

        sim("normal")
        closed = wait_until("excursão encerrada",
                            lambda: [e for e in excursions("CF-01", "CLOSED") if e["excursionId"] == opened["excursionId"]],
                            timeout=150)[0]
        back, closed_at = parse_ts(closed["backInRangeSince"]), parse_ts(closed["closedAt"])
        log(f"de volta à faixa às {closed['backInRangeSince']}; encerrada às {closed['closedAt']}")
        assert closed_at - back >= timedelta(seconds=29), "encerrou antes de 30 s dentro da faixa"
        rec = watch.wait_for("excursion.closed", lambda e: e["type"] == "torre.telemetry.excursion.closed.v1"
                             and e["data"]["excursionId"] == opened["excursionId"])
        assert_matches_contract(rec["value"], key=rec["key"])
        assert rec["value"]["correlationid"] == opened["excursionId"]
    finally:
        watch.close()


def test_03_sensor_offline_becomes_no_signal_and_never_shows_a_temperature():
    make_zone_quiet("CF-02")
    watch = EventWatch(TOPIC)
    try:
        sim("sensor-offline", "cf02-s1")
        wait_until("cf02-s1 em NO_SIGNAL",
                   lambda: next(s for s in zone("CF-02")["sensors"] if s["sensorId"] == "cf02-s1")["status"] == "NO_SIGNAL",
                   timeout=60)
        # While it stays off: no temperature for it and the zone is never shown as NORMAL.
        for _ in range(15):
            z = zone("CF-02")
            s1 = next(s for s in z["sensors"] if s["sensorId"] == "cf02-s1")
            assert s1["status"] == "NO_SIGNAL" and s1["celsius"] is None and s1["sensorTime"] is None, s1
            assert z["status"] != "NORMAL", z["status"]
            time.sleep(1)
        rec = watch.wait_for("sensor.status.changed para NO_SIGNAL",
                             lambda e: e["type"] == "torre.telemetry.sensor.status.changed.v1"
                             and e["data"]["sensorId"] == "cf02-s1" and e["data"]["status"] == "NO_SIGNAL")
        assert_matches_contract(rec["value"], key=rec["key"])
        snap = watch.wait_for("snapshot de CF-02 com o sensor sem sinal",
                              lambda e: e["type"] == "torre.telemetry.zone.snapshot.v1" and e["subject"] == "CF-02"
                              and any(s["sensorId"] == "cf02-s1" and s["status"] == "NO_SIGNAL" for s in e["data"]["sensors"]))
        assert_matches_contract(snap["value"], key=snap["key"])
        assert snap["value"]["data"]["status"] == "NO_SIGNAL"

        sim("normal")
        wait_until("cf02-s1 de volta", lambda: zone("CF-02")["status"] == "NORMAL", timeout=60)
    finally:
        watch.close()


def test_sensor_drift_raises_a_divergence_alert():
    make_zone_quiet("CF-02")
    watch = EventWatch(TOPIC)
    try:
        sim("sensor-drift", "cf02-s1")
        rec = watch.wait_for("divergence.changed ACTIVE em CF-02",
                             lambda e: e["type"] == "torre.telemetry.divergence.changed.v1"
                             and e["subject"] == "CF-02" and e["data"]["state"] == "ACTIVE", timeout=60)
        assert_matches_contract(rec["value"], key=rec["key"])
        assert rec["value"]["data"]["deltaC"] > rec["value"]["data"]["limitC"]
        assert zone("CF-02")["divergence"]["active"] is True
        sim("normal")
        rec = watch.wait_for("divergence.changed CLEARED", lambda e: e["type"] == "torre.telemetry.divergence.changed.v1"
                             and e["subject"] == "CF-02" and e["data"]["state"] == "CLEARED", timeout=60)
        assert_matches_contract(rec["value"], key=rec["key"])
    finally:
        watch.close()


def test_isolated_out_of_range_reading_does_not_open():
    make_zone_quiet("CF-02")
    before = {e["excursionId"] for e in excursions("CF-02")}
    at = ago(0)
    publish_as_sensor("cf02-s2", [reading("cf02-s2", at, 30.0, 900_000_001)])
    with telemetry_db() as db:
        wait_until("a leitura isolada de 30 °C foi gravada", lambda: db.execute(
            "SELECT count(*) FROM readings WHERE sensor_id = 'cf02-s2' AND sensor_time = %s AND celsius = 30",
            (at,)).fetchone()[0] == 1, timeout=10)
    time.sleep(45)  # more than the 30 s threshold
    assert {e["excursionId"] for e in excursions("CF-02")} == before
    assert zone("CF-02")["status"] == "NORMAL"


def test_duplicate_reading_is_stored_once():
    at = ago(3600)  # an hour ago: outside the evaluation window, it cannot disturb the zone
    payload = reading("seca-s1", at, 24.5, 910_000_000 + int(time.time()) % 1000)
    dup_before = stats()["duplicates"]
    publish_as_sensor("seca-s1", [payload, payload, payload])
    wait_until("duplicatas contadas", lambda: stats()["duplicates"] >= dup_before + 2, timeout=10)
    with telemetry_db() as db:
        n = db.execute("SELECT count(*) FROM readings WHERE sensor_id = 'seca-s1' AND sensor_time = %s", (at,)).fetchone()[0]
    assert n == 1


def test_late_and_out_of_order_readings_keep_sensor_time_and_arrival_time():
    newer, older = ago(1800), ago(1860)
    ooo_before = stats()["outOfOrder"]
    seq = 920_000_000 + int(time.time()) % 1000
    publish_as_sensor("seca-s2", [reading("seca-s2", newer, 25.1, seq + 1), reading("seca-s2", older, 25.0, seq)])
    wait_until("leituras fora de ordem contadas", lambda: stats()["outOfOrder"] >= ooo_before + 2, timeout=10)
    with telemetry_db() as db:
        rows = db.execute("""SELECT sensor_time, received_at, celsius::float8 FROM readings
                             WHERE sensor_id = 'seca-s2' AND sensor_time IN (%s, %s) ORDER BY sensor_time""",
                          (older, newer)).fetchall()
    assert [r[2] for r in rows] == [25.0, 25.1]
    for sensor_time, received_at, _ in rows:
        assert received_at - sensor_time > timedelta(minutes=29), "a hora de chegada precisa ser guardada à parte"


def test_a_broken_message_never_stops_the_queue_of_the_other_sensors():
    """PostgreSQL refuses a NUL byte in text. A refused message that cannot be recorded is never acknowledged,
    and the broker holds everything behind it: one broken sensor would silence the whole warehouse."""
    rejected_before = stats()["rejected"]
    publish_as_sensor("cf01-s1", [b"\x00", b"\xff\xfe\x00", b'{"sensorId":"cf01-s1\x00"}'])
    marker = 930_000_000 + uuid.uuid4().int % 1_000_000
    publish_as_sensor("seca-s2", [reading("seca-s2", ago(0), 23.0, marker)])

    def stored():
        with telemetry_db() as db:
            return db.execute("SELECT count(*) FROM readings WHERE seq = %s", (marker,)).fetchone()[0] == 1
    wait_until("a leitura de outro sensor, publicada depois do lixo", stored, timeout=15)
    assert stats()["rejected"] >= rejected_before + 3


def test_forged_payload_is_rejected_and_recorded():
    rejected_before = stats()["rejected"]
    marker = 930_000_000 + uuid.uuid4().int % 1_000_000  # unique seq, to find the row afterwards
    # Authenticated as cf01-s2 (the broker only lets it publish on its own topic) but claiming to be cf01-s1.
    publish_as_sensor("cf01-s2", [reading("cf01-s1", ago(0), 5.0, marker)])
    wait_until("recusa contada", lambda: stats()["rejected"] >= rejected_before + 1, timeout=10)
    with telemetry_db() as db:
        row = db.execute("SELECT topic, reason FROM rejected_readings WHERE payload LIKE %s",
                         (f"%{marker}%",)).fetchone()
        stored = db.execute("SELECT count(*) FROM readings WHERE seq = %s", (marker,)).fetchone()[0]
    assert row and row[0] == "torre/v1/sensors/cf01-s2/reading", row
    assert "difere do tópico" in row[1], row[1]
    assert stored == 0
