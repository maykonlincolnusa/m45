"""Physics of the simulated zones: the scripted failures produce what the demo needs."""

import json
import os
import unittest
from collections import defaultdict

import sim

DEMO_MAX_OUT_S = 30


def run(zone: sim.ZoneState, seconds: float, outside: float = 33.0, start: float = 0.0):
    """Steps the zone and returns [(t, air_c)] every step."""
    out, t = [], start
    while t < start + seconds:
        t += sim.STEP_SECONDS
        zone.step(t, sim.STEP_SECONDS, outside)
        out.append((t, zone.air_c))
    return out


def longest_above(series, limit):
    best = cur = 0.0
    for _, c in series:
        cur = cur + sim.STEP_SECONDS if c > limit else 0.0
        best = max(best, cur)
    return best


def cold_zone():
    z = sim.ZoneState(code="CF-01", cold=True, nominal_c=5.0, temp_c=0.0)
    z.temp_c = z.target(33.0)
    return z


class Physics(unittest.TestCase):
    def test_normal_cold_room_stays_in_range_with_hot_outside(self):
        series = run(cold_zone(), 300, outside=40.0)
        self.assertTrue(all(2.0 < c < 8.0 for _, c in series))

    def test_door_open_spike_is_shorter_than_the_demo_threshold(self):
        z = cold_zone()
        z.door_until = sim.DOOR_OPEN_SECONDS
        series = run(z, 60)
        peak = max(c for _, c in series)
        above = longest_above(series, 8.0)
        self.assertGreater(peak, 8.0, "door-open must leave the range (a real spike)")
        self.assertLess(above, DEMO_MAX_OUT_S / 2, f"{above:.1f}s above 8 °C is too close to the threshold")

    def test_cooling_failure_leaves_the_range_for_longer_than_the_threshold(self):
        z = cold_zone()
        z.cooling_failed = True
        series = run(z, 120)
        self.assertGreater(longest_above(series, 8.0), 2 * DEMO_MAX_OUT_S)
        self.assertAlmostEqual(series[-1][1], sim.COLD_FAILURE_TARGET_C, delta=0.5)

    def test_back_to_normal_returns_to_range(self):
        z = cold_zone()
        z.cooling_failed = True
        run(z, 120)
        z.cooling_failed = False
        series = run(z, 120, start=120)
        self.assertLess(series[-1][1], 6.0)


class Commands(unittest.TestCase):
    def setUp(self):
        with open(os.environ.get("SEED_PATH", "/seed/warehouse.json"), encoding="utf-8") as f:
            self.sim = sim.Simulator(json.load(f), defaultdict(lambda: "segredo-de-teste"))

    def test_validates_targets(self):
        for name, target in (("cooling-failure", "XX"), ("sensor-drift", "zz-1"), ("explode", None), ("normal", "CF-01"),
                             ("reader-offline", "cf01-s1"), ("truck-arrival", "CAM-900001")):
            with self.assertRaises(ValueError):
                self.sim.command(name, target)

    def test_normal_resets_everything(self):
        self.sim.command("cooling-failure", "CF-01")
        self.sim.command("sensor-offline", "cf01-s1")
        self.sim.command("reader-offline", "doca-01")
        self.assertTrue(self.sim.yard.readers["doca-01"].offline)
        self.sim.command("normal", None)
        self.assertFalse(self.sim.zones["CF-01"].cooling_failed)
        self.assertFalse(self.sim.sensors["cf01-s1"].offline)
        self.assertFalse(self.sim.yard.readers["doca-01"].offline)

    def test_status_has_no_password(self):
        self.assertNotIn("segredo-de-teste", json.dumps(self.sim.status()))


if __name__ == "__main__":
    unittest.main()
