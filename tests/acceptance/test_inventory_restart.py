"""Acceptance test 9: the inventory is stopped during an excursion and started again; the quarantine is
applied without loss. scripts/test.sh runs the first part with the inventory stopped, starts it, then
runs the second part. Both parts are skipped when run on their own."""

import os

import pytest

from helpers import balances, excursions, holds, log, make_zone_quiet, release_open_holds, sim, wait_until


def orchestrated():
    if os.environ.get("TORRE_ORCHESTRATED") != "1":
        pytest.skip("só roda pelo scripts/test.sh, que para e religa o estoque")


@pytest.mark.inventory_down
def test_09_part1_excursion_opens_while_the_inventory_is_stopped():
    orchestrated()
    make_zone_quiet("CF-01")
    sim("cooling-failure", "CF-01")
    opened = wait_until("excursão aberta em CF-01", lambda: excursions("CF-01", "OPEN"), timeout=150)[0]
    log(f"excursão {opened['excursionId']} aberta com o estoque parado; a falha continua ligada")


@pytest.mark.inventory_back
def test_09_part2_quarantine_is_applied_after_the_restart():
    orchestrated()
    try:
        opened = excursions("CF-01", "OPEN")
        assert opened, "a excursão aberta na parte 1 deveria continuar aberta"
        exc_id = opened[0]["excursionId"]
        cf01_stock = {(b["lotId"], b["positionCode"]) for b in balances("CF-01") if b["onHand"] > 0}
        held = wait_until("quarentena aplicada depois da volta",
                          lambda: {(h["lotId"], h["positionCode"]) for h in holds(excursion_id=exc_id)} == cf01_stock,
                          timeout=90)
        log(f"quarentena aplicada na volta: {len(cf01_stock)} saldos")
        assert held
    finally:
        sim("normal")
        release_open_holds()
