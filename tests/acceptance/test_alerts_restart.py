"""A service that stops sends no event. scripts/test.sh stops the yard service with this test running around it:
the central has to notice the silence by itself, say it, and say when it is over."""

import os

import pytest

import alerts

pytestmark = pytest.mark.restart


def test_the_stopped_service_was_announced_and_its_return_too():
    if "DOWN_FROM" not in os.environ:
        pytest.skip("só roda pelo scripts/test.sh, que para e religa os serviços")
    recent = alerts.get("/occurrences", limit=200)["occurrences"]
    for name in ("telemetry", "yard"):
        found = [o for o in recent if o["kind"] == "SERVICE_DOWN" and o["label"] == name and o["openedAt"] >= os.environ["DOWN_FROM"][:19]]
        assert len(found) == 1, f"{name}: {found}"
        end = alerts.ends(found[0]["occurrenceId"], 30)["occurrence"]
        assert (end["severity"], end["domain"], end["closedAs"]) == ("CRITICAL", "system", "RESOLVED"), end
