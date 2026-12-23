"""Synthetic training data from the simulator's own physics (services/simulator/sim.py, copied into the image).

Each sequence is 4 minutes of the two sensors of one cold room (profile 2 to 8 °C), read every 2 s, under
one scenario: normal operation, a door opened for a few seconds, a cooling failure or a miscalibrated sensor.
Outside temperature, set point, sensor bias, noise and the physics constants vary around the simulator's
values, so the model does not learn one exact curve. demo=True uses exactly the simulator's values.

The labels are the physical truth at each reading. The reference for comparison is the telemetry rule
(services/go/internal/telemetry/evaluate.go): the zone is out of range when ANY sensor is out of range,
and the excursion opens after 30 s like that (demonstration profile)."""

from __future__ import annotations

import random
from dataclasses import dataclass

import numpy as np

import sim

CLASSES = ["NORMAL", "DOOR_OPEN", "COOLING_FAILURE", "SENSOR_DRIFT"]
LABELS_PT = {
    "NORMAL": "Normal",
    "DOOR_OPEN": "Porta aberta",
    "COOLING_FAILURE": "Falha de refrigeração",
    "SENSOR_DRIFT": "Sensor descalibrado",
}
MIN_C, MAX_C = 2.0, 8.0          # demonstration profile of the cold rooms
MAX_OUT_S = 30.0                 # time out of range before the rule opens an excursion
READ_EVERY_S = 2.0               # the simulator's SENSOR_INTERVAL_SECONDS
SEQ_SECONDS = 240.0
WINDOW = 30                      # readings seen by the model: the last 60 s
FEATURES = 4

# Physics constants of sim.py that vary per sequence: (low, high) around the simulator's value.
VARIED = {
    "COLD_TAU_S": (15.0, 25.0),
    "COLD_FAILURE_TARGET_C": (10.0, 14.0),
    "DOOR_PEAK_OFFSET_C": (3.5, 7.0),
    "DOOR_RISE_TAU_S": (1.0, 2.5),
    "DOOR_FALL_TAU_S": (3.0, 6.0),
}


@dataclass
class Sequence:
    scenario: str
    readings: np.ndarray            # (n, 2): °C of the two sensors
    labels: np.ndarray              # (n,): class index at each reading
    onset: int | None               # first reading at or after the start of the event
    rule_opens: int | None          # reading at which the telemetry rule opens an excursion


def rule_open_index(readings: np.ndarray) -> int | None:
    """First reading at which ANY sensor has been out of range for MAX_OUT_S without interruption."""
    since = None
    for i, row in enumerate(readings):
        out = bool(np.any((row < MIN_C) | (row > MAX_C)))
        if not out:
            since = None
            continue
        since = i if since is None else since
        if (i - since) * READ_EVERY_S >= MAX_OUT_S:
            return i
    return None


def simulate(rng: random.Random, scenario: str, demo: bool = False) -> Sequence:
    assert scenario in CLASSES, scenario
    original = {k: getattr(sim, k) for k in VARIED}
    try:
        if not demo:
            for k, (lo, hi) in VARIED.items():
                setattr(sim, k, rng.uniform(lo, hi))
        nominal = 5.0 if demo else rng.uniform(3.5, 6.5)
        outside = sim.FALLBACK_OUTSIDE_C if demo else rng.uniform(10.0, 38.0)
        bias = [0.0, 0.0] if demo else [rng.uniform(-0.3, 0.3), rng.uniform(-0.3, 0.3)]
        noise = sim.NOISE_SD_C if demo else rng.uniform(0.03, 0.10)
        onset_s = None if scenario == "NORMAL" else (100.0 if demo else rng.uniform(60.0, 180.0))
        door_s = sim.DOOR_OPEN_SECONDS if demo else rng.uniform(3.0, 20.0)
        drift = sim.DRIFT_C if demo else rng.choice([-1.0, 1.0]) * rng.uniform(1.5, 3.5)
        drift_sensor = 1 if demo else rng.randrange(2)

        zone = sim.ZoneState(code="CF-X", cold=True, nominal_c=nominal, temp_c=0.0)
        zone.temp_c = zone.target(outside)
        n = int(SEQ_SECONDS / READ_EVERY_S)
        readings = np.zeros((n, 2), dtype=np.float32)
        labels = np.zeros(n, dtype=np.int64)
        onset = None
        t, dt, next_read, i = 0.0, sim.STEP_SECONDS, READ_EVERY_S, 0
        while i < n:
            started = onset_s is not None and t >= onset_s
            if started and scenario == "COOLING_FAILURE":
                zone.cooling_failed = True
            if started and scenario == "DOOR_OPEN" and zone.door_until == 0.0:
                zone.door_until = onset_s + door_s
            zone.step(t, dt, outside)
            t += dt
            if t + 1e-9 < next_read:
                continue
            next_read += READ_EVERY_S
            values = [zone.air_c + bias[k] + rng.gauss(0.0, noise) for k in range(2)]
            if started and scenario == "SENSOR_DRIFT":
                values[drift_sensor] += drift
            readings[i] = np.round(values, 2)
            if started and onset is None:
                onset = i
            if started:
                if scenario == "DOOR_OPEN":
                    # Door still open, or the air near the sensors still coming back down.
                    labels[i] = 1 if (t < zone.door_until or zone.door_offset_c > 0.3) else 0
                else:
                    labels[i] = CLASSES.index(scenario)
            i += 1
        return Sequence(scenario, readings, labels, onset, rule_open_index(readings))
    finally:
        for k, v in original.items():
            setattr(sim, k, v)


def features(readings: np.ndarray) -> np.ndarray:
    """Per reading: both sensors relative to the middle of the range, their difference and the change of the
    mean since the previous reading, all scaled by the half range (3 °C)."""
    half, mid = (MAX_C - MIN_C) / 2, (MAX_C + MIN_C) / 2
    mean = readings.mean(axis=1)
    delta = np.concatenate([[0.0], np.diff(mean)])
    f = np.stack([(readings[:, 0] - mid) / half, (readings[:, 1] - mid) / half,
                  (readings[:, 0] - readings[:, 1]) / half, delta / half * 5], axis=1)
    return f.astype(np.float32)


def generate(seed: int, per_class: int) -> list[Sequence]:
    rng = random.Random(seed)
    return [simulate(rng, scenario) for scenario in CLASSES for _ in range(per_class)]


def windows(seqs: list[Sequence], stride: int = 1) -> tuple[np.ndarray, np.ndarray]:
    xs, ys = [], []
    for s in seqs:
        f = features(s.readings)
        for end in range(WINDOW, len(f) + 1, stride):
            xs.append(f[end - WINDOW:end])
            ys.append(s.labels[end - 1])
    return np.stack(xs), np.array(ys, dtype=np.int64)
