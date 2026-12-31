"""How the panel behaves when something fails or the screen is small. A service that does not answer must never
look like good news; a failed refresh must not erase what a person is typing; every screen must fit a phone.
The failures are produced in the browser, which receives another answer: no service stops here, and the same
test gives the same result whatever the warehouse is doing."""

from __future__ import annotations

import json
import re

import pytest
from playwright.sync_api import Route, expect, sync_playwright

import forward
from browser import PANEL, empty_yard, login, post, watch

pytestmark = pytest.mark.panel

SCREENS = ("/torre", "/patio", "/lotes", "/quarentena", "/pedidos", "/auditoria", "/zonas/CF-01", "/tv")


def answer(status: int, body: dict):
    """The same headers the panel API sends: without them the browser would refuse the answer for another reason."""
    def fulfil(route: Route) -> None:
        route.fulfill(status=status, content_type="application/json", body=json.dumps(body),
                      headers={"access-control-allow-origin": PANEL, "access-control-allow-credentials": "true"})
    return fulfil


DOWN = answer(502, {"error": "serviço indisponível no momento"})


@pytest.fixture(scope="module")
def page():
    forward.start()
    with sync_playwright() as p:
        browser = p.chromium.launch()
        ctx = browser.new_context(viewport={"width": 1280, "height": 720}, locale="pt-BR")
        page = ctx.new_page()
        problems = watch(page)
        login(page, "gestor.demo")
        yield page
        browser.close()
    assert not problems, f"problemas no navegador: {problems}"


def test_a_silent_service_is_shown_as_unknown_never_as_zero(page):
    holds = "**/api/holds?*"
    page.route(holds, DOWN)
    page.goto(f"{PANEL}/torre")
    counter = page.locator(".stat", has_text="lotes em quarentena").locator(".stat-value")
    expect(counter).to_have_text("—")
    expect(page.get_by_text("Sem resposta de: estoque")).to_be_visible()
    expect(page.locator("article.zone").first).to_contain_text("quarentena: sem resposta do estoque")
    for step in ("3. Quarentena", "5. Qualidade"):
        expect(page.locator(".flow-step", has_text=step)).to_contain_text("sem resposta do serviço")
    expect(page.get_by_role("navigation").get_by_title("Sem resposta do serviço").first).to_be_visible()

    # The service is back and no event arrives: the screen asks again by itself.
    page.unroute(holds)
    page.route(holds, answer(200, {"holds": []}))
    expect(counter).to_have_text("0", timeout=20_000)
    expect(page.get_by_text("Sem resposta de: estoque")).to_have_count(0)
    page.unroute(holds)


def test_a_failed_refresh_keeps_what_the_person_is_typing(page):
    empty_yard(page)
    post(page, "/api/simulator/commands", {"command": "truck-arrival"})
    page.goto(f"{PANEL}/patio")
    page.get_by_role("button", name=re.compile("^Recusar ")).first.click(timeout=20_000)
    box = page.get_by_label("Por que recusar?")
    box.fill("O motorista pediu para esperar o conferente")
    late = page.get_by_text("O que está abaixo pode estar desatualizado")
    page.route("**/api/yard", DOWN)
    expect(late).to_be_visible(timeout=15_000)
    expect(box).to_have_value("O motorista pediu para esperar o conferente")
    page.unroute("**/api/yard")
    expect(late).to_have_count(0, timeout=15_000)
    expect(box).to_have_value("O motorista pediu para esperar o conferente")
    empty_yard(page)


def test_every_screen_fits_a_phone(page):
    phone = page.context.browser.new_context(viewport={"width": 390, "height": 844}, locale="pt-BR", storage_state=page.context.storage_state())
    small = phone.new_page()
    problems = watch(small)
    too_wide = {}
    for path in SCREENS:
        small.goto(PANEL + path)
        expect(small.locator("h1").first).to_be_visible()
        small.wait_for_timeout(1000)  # the data arrives after the title
        width = small.evaluate("document.documentElement.scrollWidth")
        if width > 390:
            too_wide[path] = width
    phone.close()
    assert not too_wide, f"telas mais largas que o celular (390 px): {too_wide}"
    assert not problems, f"problemas no navegador: {problems}"
