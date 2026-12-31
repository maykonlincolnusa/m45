"""The alerts central as its users see it: one queue with what needs a person, in every domain."""

from __future__ import annotations

import os

import httpx

from helpers import auth, wait_until

ALERTS = os.environ.get("ALERTS_URL", "http://alerts:8080")
CLEANUP = "Limpeza do teste de aceite (ambiente de demonstração)."


def get(path: str, user: str = "gestor.demo", **params) -> dict:
    r = httpx.get(f"{ALERTS}{path}", params=params, headers=auth(user), timeout=10)
    assert r.status_code == 200, f"GET {path}: {r.status_code} {r.text}"
    return r.json()


def acknowledge(occurrence_id: str, user: str = "operador.demo") -> httpx.Response:
    return httpx.post(f"{ALERTS}/occurrences/{occurrence_id}/acknowledge", json={}, headers=auth(user), timeout=15)


def close(occurrence_id: str, how: str, justification: str = CLEANUP, user: str = "gestor.demo") -> httpx.Response:
    return httpx.post(f"{ALERTS}/occurrences/{occurrence_id}/close", json={"as": how, "justification": justification},
                      headers=auth(user), timeout=15)


def running(kind: str, label: str) -> dict | None:
    """The occurrence of this situation that is not over yet."""
    for status in ("OPEN", "ACKNOWLEDGED"):
        for o in get("/occurrences", status=status, limit=200)["occurrences"]:
            if o["kind"] == kind and o["label"] == label:
                return o
    return None


def appears(kind: str, label: str, timeout: float = 15) -> dict:
    return wait_until(f"ocorrência {kind} de {label}", lambda: running(kind, label), timeout, every=0.5)


def one(occurrence_id: str) -> dict:
    return get(f"/occurrences/{occurrence_id}")


def ends(occurrence_id: str, timeout: float = 15) -> dict:
    def over():
        o = one(occurrence_id)
        return o if o["occurrence"]["status"] == "CLOSED" else None
    return wait_until("fim da ocorrência", over, timeout, every=0.5)


def service(name: str) -> dict:
    return next(s for s in get("/board")["services"] if s["name"] == name)
