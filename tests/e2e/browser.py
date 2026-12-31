"""What every browser test shares: the addresses a person uses, a real login at Keycloak, the panel API under
the same rules as the panel, and the errors a page must not have."""

from __future__ import annotations

import os
import re
import time
from datetime import datetime

import pytest
from playwright.sync_api import Page, expect

PANEL = "http://localhost:3000"
API = "http://localhost:4000"
PASSWORDS = {"gestor.demo": "DEMO_MANAGER_PASSWORD", "qualidade.demo": "DEMO_QUALITY_PASSWORD", "operador.demo": "DEMO_OPERATOR_PASSWORD"}


def step(text: str) -> None:
    print(f"[{datetime.now().strftime('%H:%M:%S')}] {text}", flush=True)


def watch(page: Page) -> list[str]:
    """Collects uncaught errors of the page and what the Content-Security-Policy refused."""
    problems: list[str] = []
    page.on("pageerror", lambda e: problems.append(f"erro na página: {e}"))
    page.on("console", lambda m: problems.append(m.text)
            if m.type == "error" and ("Content Security Policy" in m.text or "Refused to" in m.text) else None)
    return problems


def login(page: Page, user: str) -> None:
    page.goto(f"{PANEL}/torre")
    page.get_by_role("button", name="Entrar").click()
    page.wait_for_url(re.compile(r"^http://localhost:8180/realms/torre/"))
    page.fill("#username", user)
    page.fill("#password", os.environ[PASSWORDS[user]])
    page.click("#kc-login")
    page.wait_for_url(f"{PANEL}/torre")
    expect(page.locator("header .user")).to_contain_text(user)


def logout(page: Page) -> None:
    page.get_by_role("button", name="Sair").click()
    page.wait_for_url(re.compile(r"^http://localhost:8180/realms/torre/protocol/openid-connect/logout"))
    page.click("#kc-logout")
    page.wait_for_url(re.compile(r"^http://localhost:3000/"))
    expect(page.get_by_role("button", name="Entrar")).to_be_visible()


def get(page: Page, path: str) -> dict:
    r = page.request.get(f"{API}{path}")
    assert r.ok, f"GET {path}: {r.status} {r.text()[:200]}"
    return r.json()


def post(page: Page, path: str, body: dict | None = None) -> dict:
    """Same rules as the panel: session cookie, the panel's Origin and the session's anti-forgery token."""
    csrf = get(page, "/auth/me")["csrfToken"]
    r = page.request.post(f"{API}{path}", headers={"origin": PANEL, "x-csrf-token": csrf}, data=body)
    assert r.ok, f"POST {path}: {r.status} {r.text()[:200]}"
    return r.json()


def wait_for(what: str, fn, timeout: float, page: Page):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        last = fn()
        if last:
            return last
        page.wait_for_timeout(2000)
    pytest.fail(f"tempo esgotado ({timeout:.0f} s): {what}; último valor: {last!r}")


def empty_yard(page: Page) -> int:
    """Records the exit of every truck in the yard, as a person does when a reader fails."""
    visits = get(page, "/api/yard")["visits"]
    for v in visits:
        post(page, f"/api/yard/visits/{v['visitId']}/step",
             {"step": "DEPARTED", "dockCode": "", "justification": "Preparação do teste: pátio vazio."})
    return len(visits)
