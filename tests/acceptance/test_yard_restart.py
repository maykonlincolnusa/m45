"""SIGTERM without losing an arrival (yard). scripts/test.sh stops the yard service, makes a simulated truck
arrive while it is down, starts it again and runs this test with the window, measured on the simulator clock.
The gate reader's message waits in the broker, and the waiting time counts from the reading at the gate, not
from the moment the service came back: the hour of arrival is what the law asks for."""

import os
from datetime import datetime

import pytest

from helpers import parse_ts, wait_until
from yard import empty_yard, get, yard

pytestmark = pytest.mark.restart


def test_a_truck_that_arrived_while_the_yard_was_stopped_keeps_its_hour_of_arrival():
    try:
        down_from, down_to = (datetime.fromisoformat(os.environ[k]) for k in ("DOWN_FROM", "DOWN_TO"))
    except KeyError:
        pytest.skip("só roda pelo scripts/test.sh, que para e religa o pátio")

    def arrived():
        return [v for v in yard()["visits"] if down_from <= parse_ts(v["arrivedAt"]) <= down_to]
    late = wait_until("a chegada que ficou no broker", arrived, timeout=20)
    try:
        assert len(late) == 1, late
        first = get(f"/visits/{late[0]['visitId']}")["steps"][0]
        assert first["to"] == "WAITING" and first["recordedName"] == "leitor portaria-01"
        assert parse_ts(first["recordedAt"]) >= down_to, "registrada antes de o serviço voltar?"
        assert late[0]["elapsedMinutes"] > 0
    finally:
        empty_yard()
