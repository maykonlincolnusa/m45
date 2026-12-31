"""The simulated trucks obey the displays of the yard, and only them."""

import json
import unittest
from datetime import datetime, timedelta, timezone

import yard_sim

T0 = datetime(2026, 12, 31, 12, 0, tzinfo=timezone.utc)


class FakeDevice:
    connected = True

    def start(self):
        pass

    def stop(self):
        return True


def fleet(n):
    return [{"code": f"CAM-{101 + i}", "type": "CARRETA", "refrigerated": False, "carrierCode": "TRN-01",
             "operation": "UNLOAD", "ownerId": "DEP-ALFA", "orderNumber": None} for i in range(n)]


SEED = {
    "docks": [{"code": "DOCA-01", "readerId": "doca-01"}, {"code": "DOCA-02", "readerId": "doca-02"}],
    "yard": {"gates": [{"id": "portaria-01"}], "vehicles": fleet(8),
             "vehicleTypes": [{"code": "CARRETA", "name": "Carreta", "capacityKg": 30000}]},
}


class Yard(unittest.TestCase):
    def setUp(self):
        self.y = yard_sim.YardSim(SEED, lambda *a: FakeDevice())
        self.mono = 1000.0
        yard_sim.time = self  # the module's clock is this test's clock
        self.show("GATE", inYard=[], released=[])

    def tearDown(self):
        import time
        yard_sim.time = time

    def monotonic(self):
        return self.mono

    def show(self, board, **content):
        self.y.on_board(f"torre/v1/yard/board/{board}", json.dumps(content).encode())

    def dock(self, status, code="CAM-101", dock="DOCA-02", end=None):
        self.show(dock, vehicleCode=code, status=status, since=yard_sim.utc(T0), expectedEndAt=end and yard_sim.utc(end))

    def seen(self, after=0.0):
        """What the readers report `after` seconds from T0, marking it as sent."""
        out = self.y.due(self.mono, T0 + timedelta(seconds=after))
        for r in out:
            self.y.mark(r, self.mono)
        return [(r.reader, r.kind, r.vehicle) for r in out]

    def test_nobody_arrives_without_a_command(self):
        self.assertEqual(self.seen(), [])

    def test_arrival_has_the_registered_data_of_the_truck_and_no_person(self):
        self.assertIn("CAM-101 chegando à portaria (Carreta, 30 t)", self.y.command("truck-arrival", None))
        [r] = self.y.due(self.mono, T0)
        topic, m = self.y.message(r, T0)
        self.assertEqual(topic, "torre/v1/gates/portaria-01/passage")
        self.assertEqual((m["gateId"], m["direction"], m["readAt"]), ("portaria-01", "IN", "2026-12-31T12:00:00.000Z"))
        self.assertEqual(set(m["arrival"]), {"vehicleCode", "vehicleType", "capacityKg", "refrigerated", "operation",
                                             "carrierCode", "ownerId", "orderNumber"})
        self.assertEqual(m["arrival"]["orderNumber"], "")
        self.assertEqual(self.seen(), [("portaria-01", "IN", "CAM-101")])
        self.assertEqual(self.seen(), [], "a chegada não se repete")

    def test_the_fleet_arrives_in_turns_and_never_twice(self):
        self.y.command("truck-arrival", None)
        self.y.command("truck-arrival", "CAM-105")
        for code in ("CAM-101", "CAM-105"):
            with self.assertRaises(yard_sim.Conflict):
                self.y.command("truck-arrival", code)
        self.assertIn("6 caminhões", self.y.command("rush-hour", None))
        with self.assertRaises(yard_sim.Conflict):
            self.y.command("rush-hour", None)
        self.assertEqual(self.seen(), [("portaria-01", "IN", c) for c in ("CAM-101", "CAM-105", "CAM-102")])
        self.mono += 2.1
        self.assertEqual(self.seen(), [("portaria-01", "IN", "CAM-103")])

    def test_a_truck_obeys_the_displays_from_the_call_to_the_exit(self):
        self.show("GATE", inYard=["CAM-101"], released=[])
        self.dock("CALLED")
        self.assertEqual(self.seen(after=1), [])
        self.assertEqual(self.seen(after=3), [("doca-02", "DOCKED", "CAM-101")])
        self.dock("DOCKED", end=T0 + timedelta(seconds=30))
        self.assertEqual(self.seen(after=29), [])
        self.assertEqual(self.seen(after=30), [("doca-02", "RELEASED", "CAM-101")])
        self.show("DOCA-02", vehicleCode=None, status=None, since=None, expectedEndAt=None)
        self.show("GATE", inYard=["CAM-101"], released=["CAM-101"])
        self.assertEqual(self.seen(after=31), [])
        self.mono += 3
        self.assertEqual(self.seen(after=34), [("portaria-01", "OUT", "CAM-101")])

    def test_a_lost_reading_is_sent_again_with_the_same_id_and_not_forever(self):
        self.dock("CALLED")
        ids, sends = set(), 0
        for _ in range(60):
            for r in self.y.due(self.mono, T0 + timedelta(seconds=10)):
                ids.add(r.event_id)
                sends += 1
                self.y.mark(r, self.mono)
            self.mono += 1
            self.show("GATE", inYard=["CAM-101"], released=[])
        self.assertEqual((len(ids), sends), (1, yard_sim.MAX_SENDS))

    def test_only_the_simulated_fleet_moves(self):
        self.show("GATE", inYard=["CAM-900001"], released=["CAM-900001"])
        self.dock("CALLED", code="CAM-900001")
        self.mono += 5
        self.assertEqual(self.seen(after=60), [])

    def test_a_reader_that_is_off_sees_nothing_until_normal(self):
        self.y.command("reader-offline", "doca-02")
        self.dock("CALLED")
        self.assertEqual(self.seen(after=10), [])
        self.y.command("reader-offline", "portaria-01")
        with self.assertRaisesRegex(yard_sim.Conflict, "registre a chegada"):
            self.y.command("truck-arrival", None)
        self.y.normal()
        self.assertEqual(self.seen(after=11), [("doca-02", "DOCKED", "CAM-101")])
        with self.assertRaisesRegex(ValueError, "leitor desconhecido"):
            self.y.command("reader-offline", "doca-99")

    def test_a_driver_nobody_calls_goes_away(self):
        self.show("GATE", inYard=["CAM-101"], released=[])
        self.assertEqual(self.seen(), [])
        self.mono += yard_sim.GIVE_UP_S
        self.show("GATE", inYard=["CAM-101"], released=[])
        self.assertEqual(self.seen(), [("portaria-01", "OUT", "CAM-101")])

    def test_old_displays_are_not_obeyed(self):
        self.dock("CALLED")
        self.mono += yard_sim.FRESH_S + 1
        self.assertEqual(self.seen(after=30), [])
        with self.assertRaisesRegex(yard_sim.Conflict, "não está respondendo"):
            self.y.command("truck-arrival", None)


if __name__ == "__main__":
    unittest.main()
