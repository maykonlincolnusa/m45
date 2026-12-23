"""SIGTERM without losing messages (telemetry). scripts/test.sh stops the telemetry service with
SIGTERM while the simulator keeps publishing, starts it again and then runs this test with the
window it was down, measured on the simulator clock (the one that stamps sensor_time). Readings
published while it was down must all be stored (the broker keeps them in the persistent session
because they were not acknowledged) and can only arrive after the restart."""

import os
from datetime import datetime, timedelta

import pytest

from helpers import telemetry_db

pytestmark = pytest.mark.restart

SENSORS = ["cf01-s1", "cf01-s2", "cf02-s1", "cf02-s2", "seca-s1", "seca-s2"]


def window():
    try:
        return (datetime.fromisoformat(os.environ["DOWN_FROM"]), datetime.fromisoformat(os.environ["DOWN_TO"]))
    except KeyError:
        pytest.skip("só roda pelo scripts/test.sh, que para e religa a telemetria")


def test_no_reading_is_lost_while_telemetry_was_stopped():
    down_from, down_to = window()
    start, end = down_from - timedelta(seconds=10), down_to + timedelta(seconds=10)
    with telemetry_db() as db:
        for sensor in SENSORS:
            rows = db.execute("""SELECT sensor_time, received_at, seq FROM readings
                                 WHERE sensor_id = %s AND sensor_time BETWEEN %s AND %s
                                   AND seq < 900000000 ORDER BY sensor_time""", (sensor, start, end)).fetchall()
            assert rows, f"{sensor}: nenhuma leitura na janela"
            seqs = [r[2] for r in rows]
            missing = sorted(set(range(seqs[0], seqs[-1] + 1)) - set(seqs))
            assert not missing, f"{sensor}: leituras perdidas (seq) {missing[:10]}"
            # Published while telemetry was down: the broker held them, so they arrive after the restart.
            during = [r for r in rows if down_from <= r[0] <= down_to]
            assert during, f"{sensor}: nada publicado enquanto a telemetria estava parada?"
            early = [(r[0].isoformat(), r[1].isoformat(), r[2]) for r in during if r[1] < down_to]
            assert not early, f"{sensor}: recebidas antes da volta (sensor_time, received_at, seq): {early}"
