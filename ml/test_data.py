"""The training data comes from the simulator's physics and behaves like the panel's scene."""

import random

import numpy as np

import excursion_data as data
import sim


def test_the_generator_uses_the_simulator_and_restores_its_constants():
    before = {k: getattr(sim, k) for k in data.VARIED}
    data.simulate(random.Random(1), "COOLING_FAILURE")
    assert {k: getattr(sim, k) for k in data.VARIED} == before


def test_with_the_simulator_values_the_scenarios_behave_like_the_demonstration():
    rng = random.Random(7)
    normal = data.simulate(rng, "NORMAL", demo=True)
    door = data.simulate(rng, "DOOR_OPEN", demo=True)
    cooling = data.simulate(rng, "COOLING_FAILURE", demo=True)
    assert normal.rule_opens is None and (normal.labels == 0).all()
    assert door.readings.max() > data.MAX_C, "o pico da porta aberta passa da faixa"
    assert door.rule_opens is None, "porta aberta por 10 s não abre excursão"
    assert cooling.rule_opens is not None
    # Failure at 100 s: about 11 s to pass 8 °C, then 30 s out of range.
    assert 130 <= cooling.rule_opens * data.READ_EVERY_S <= 160


def test_labels_follow_the_event_and_windows_have_the_model_shape():
    seqs = data.generate(3, 3)
    x, y = data.windows(seqs, stride=1)
    assert x.shape[1:] == (data.WINDOW, data.FEATURES) and x.dtype == np.float32
    assert set(np.unique(y)) <= set(range(len(data.CLASSES)))
    for s in seqs:
        if s.scenario in ("COOLING_FAILURE", "SENSOR_DRIFT"):
            assert (s.labels[:s.onset] == 0).all()
            assert (s.labels[s.onset:] == data.CLASSES.index(s.scenario)).all()
        if s.scenario == "DOOR_OPEN":
            assert (s.labels[:s.onset] == 0).all() and (s.labels == 1).any() and s.labels[-1] == 0


def test_the_same_seed_gives_the_same_data():
    a, b = data.generate(11, 1), data.generate(11, 1)
    assert all(np.array_equal(p.readings, q.readings) for p, q in zip(a, b))
