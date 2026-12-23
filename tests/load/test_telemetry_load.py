"""Load test of the telemetry over MQTT (Etapa 7), run by scripts/load.sh against the running stack.

The six sensors publish with their own credentials (QoS 1, as the real ones), in steps of increasing
rate. Each reading carries the zone's current temperature, so no excursion or divergence opens, and a
seq far above the simulator's, so the test finds its own rows. For each step the test measures, in the
telemetry database:
- how many acknowledged readings were stored (loss = acknowledged by the broker and never stored);
- the ingest rate (stored readings over the time between the first and the last arrival);
- the latency from the sensor time to the arrival at the telemetry (p50, p95, p99 and max).

Rates and duration come from LOAD_RATES (total readings per second, comma separated) and LOAD_SECONDS.
The numbers are printed as a table and as JSON; every number is measured by this run."""

from __future__ import annotations

import json
import os
import sys
import threading
import time
import uuid
from datetime import datetime, timedelta, timezone
from pathlib import Path

import paho.mqtt.client as mqtt
import pytest

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "acceptance"))
from helpers import env, log, telemetry_db, zones  # noqa: E402

pytestmark = pytest.mark.load

SENSORS = ["cf01-s1", "cf01-s2", "cf02-s1", "cf02-s2", "seca-s1", "seca-s2"]
RATES = [int(r) for r in os.environ.get("LOAD_RATES", "60,300,600,1200").split(",")]
SECONDS = float(os.environ.get("LOAD_SECONDS", "20"))
SEQ_BASE = 2_000_000_000          # the simulator counts from 0; these rows are the test's own
SEQ_STEP = 10_000_000


def zone_temperatures() -> dict[str, float]:
    """Current mean of each zone, so the load keeps every zone exactly as it is (no excursion)."""
    out = {}
    for code, z in zones().items():
        live = [s["celsius"] for s in z["sensors"] if s["status"] == "OK" and isinstance(s.get("celsius"), (int, float))]
        out[code] = round(sum(live) / len(live), 1) if live else None
    return out


def sensor_zone(sensor: str) -> str:
    return {"cf01": "CF-01", "cf02": "CF-02", "seca": "SECA"}[sensor.split("-")[0]]


class Publisher(threading.Thread):
    """One sensor: publishes at a fixed rate for a fixed time and counts what the broker acknowledged."""

    def __init__(self, sensor: str, rate: float, seconds: float, celsius: float, seq0: int):
        super().__init__(daemon=True)
        self.sensor, self.rate, self.seconds, self.celsius, self.seq0 = sensor, rate, seconds, celsius, seq0
        self.sent = 0
        self.infos: list[mqtt.MQTTMessageInfo] = []
        self.error: str | None = None

    def run(self) -> None:
        client = mqtt.Client(mqtt.CallbackAPIVersion.VERSION2, client_id=f"load-{uuid.uuid4().hex[:12]}",
                             protocol=mqtt.MQTTv311)
        client.username_pw_set(self.sensor, env(f"MQTT_SENSOR_{self.sensor.upper().replace('-', '_')}_PASSWORD"))
        client.max_inflight_messages_set(100)
        client.max_queued_messages_set(0)
        try:
            client.connect("mosquitto", 1883, keepalive=30)
            client.loop_start()
            topic = f"torre/v1/sensors/{self.sensor}/reading"
            n = int(self.rate * self.seconds)
            start = time.monotonic()
            last = datetime.min.replace(tzinfo=timezone.utc)
            for i in range(n):
                due = start + i / self.rate
                wait = due - time.monotonic()
                if wait > 0:
                    time.sleep(wait)
                now = datetime.now(timezone.utc)
                if now <= last:  # (sensor, sensor time) is unique: never repeat an instant
                    now = last + timedelta(microseconds=1)
                last = now
                body = json.dumps({"sensorId": self.sensor, "sensorTime": now.isoformat(timespec="microseconds").replace("+00:00", "Z"),
                                   "celsius": self.celsius, "seq": self.seq0 + i})
                self.infos.append(client.publish(topic, body, qos=1))
                self.sent += 1
            deadline = time.monotonic() + 60
            for info in self.infos:
                info.wait_for_publish(timeout=max(0.1, deadline - time.monotonic()))
        except Exception as exc:  # reported by the test, never swallowed
            self.error = repr(exc)
        finally:
            client.disconnect()
            client.loop_stop()

    @property
    def acked(self) -> int:
        return sum(1 for i in self.infos if i.is_published())


def stored_rows(lo: int, hi: int, since: datetime) -> dict:
    with telemetry_db() as db:
        row = db.execute("""
            SELECT count(*),
                   percentile_cont(ARRAY[0.5, 0.95, 0.99]) WITHIN GROUP (ORDER BY extract(epoch FROM received_at - sensor_time)),
                   max(extract(epoch FROM received_at - sensor_time)),
                   min(received_at), max(received_at)
              FROM readings
             WHERE seq BETWEEN %s AND %s AND sensor_time >= %s""", (lo, hi, since)).fetchone()
    count, pcts, worst, first, last = row
    return {"count": count, "pcts": pcts or [None, None, None], "max": worst, "first": first, "last": last}


def run_step(step: int, rate: int, temps: dict[str, float]) -> dict:
    per_sensor = rate / len(SENSORS)
    since = datetime.now(timezone.utc) - timedelta(seconds=1)
    lo = SEQ_BASE + step * SEQ_STEP
    pubs = [Publisher(s, per_sensor, SECONDS, temps[sensor_zone(s)], lo + k * (SEQ_STEP // len(SENSORS)))
            for k, s in enumerate(SENSORS)]
    t0 = time.monotonic()
    for p in pubs:
        p.start()
    for p in pubs:
        p.join(timeout=SECONDS + 120)
    publish_s = time.monotonic() - t0
    errors = [f"{p.sensor}: {p.error}" for p in pubs if p.error]
    assert not errors, errors
    sent, acked = sum(p.sent for p in pubs), sum(p.acked for p in pubs)

    # Wait until the telemetry has stored everything acknowledged, or until it stops making progress.
    hi = lo + SEQ_STEP - 1
    stored, still, deadline = -1, 0, time.monotonic() + 180
    while time.monotonic() < deadline:
        now = stored_rows(lo, hi, since)
        if now["count"] >= acked:
            stored = now["count"]
            break
        still = still + 1 if now["count"] == stored else 0
        stored = now["count"]
        if still >= 10:  # 10 s without a single new row
            break
        time.sleep(1)
    m = stored_rows(lo, hi, since)
    span = (m["last"] - m["first"]).total_seconds() if m["first"] and m["last"] else 0
    p50, p95, p99 = (round(v * 1000) if v is not None else None for v in m["pcts"])
    return {
        "taxa_alvo_por_s": rate,
        "enviadas": sent,
        "confirmadas_pelo_broker": acked,
        "gravadas": m["count"],
        "perdidas": acked - m["count"],
        "publicacao_s": round(publish_s, 1),
        "vazao_de_gravacao_por_s": round(m["count"] / span, 1) if span > 0 else None,
        "latencia_ms": {"p50": p50, "p95": p95, "p99": p99, "max": round(m["max"] * 1000) if m["max"] is not None else None},
    }


def test_telemetry_keeps_up_with_mqtt_load_without_losing_acknowledged_readings():
    temps = zone_temperatures()
    assert all(v is not None for v in temps.values()), f"zona sem leitura para usar como base: {temps}"
    log(f"carga: {len(SENSORS)} sensores, degraus de {RATES} leituras/s, {SECONDS:.0f} s cada; temperaturas {temps}")
    results = []
    for step, rate in enumerate(RATES):
        r = run_step(step, rate, temps)
        results.append(r)
        lat = r["latencia_ms"]
        log(f"{rate:>5}/s: {r['confirmadas_pelo_broker']} confirmadas, {r['gravadas']} gravadas, {r['perdidas']} perdidas; "
            f"gravação {r['vazao_de_gravacao_por_s']}/s; latência p50 {lat['p50']} ms, p95 {lat['p95']} ms, "
            f"p99 {lat['p99']} ms, máx {lat['max']} ms")
    print("RESULTADO_CARGA " + json.dumps({"sensores": len(SENSORS), "segundos_por_degrau": SECONDS, "degraus": results},
                                          ensure_ascii=False))
    for r in results:
        assert r["confirmadas_pelo_broker"] == r["enviadas"], f"o broker não confirmou todas as leituras: {r}"
        assert r["perdidas"] == 0, f"leitura confirmada pelo broker e não gravada: {r}"
