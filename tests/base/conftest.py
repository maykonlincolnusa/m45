import json
import os
from pathlib import Path

import pytest

CONTRACTS = Path(os.environ.get("CONTRACTS_DIR", "/work/contracts"))
SEED = Path(os.environ.get("SEED_DIR", "/work/seed"))


@pytest.fixture(scope="session")
def catalog() -> dict:
    return json.loads((CONTRACTS / "events" / "catalog.v1.json").read_text(encoding="utf-8"))


@pytest.fixture(scope="session")
def seed() -> dict:
    return json.loads((SEED / "warehouse.json").read_text(encoding="utf-8"))


def env(name: str) -> str:
    value = os.environ.get(name)
    if not value:
        pytest.fail(f"variável de ambiente {name} ausente (o contêiner de testes lê o .env)")
    return value
