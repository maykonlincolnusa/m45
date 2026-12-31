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
from browser import PANEL, empty_yard, get, login, post, watch

pytestmark = pytest.mark.panel

SCREENS = ("/torre", "/relatorio", "/temperatura", "/excursoes", "/quarentena", "/pedidos", "/qualidade", "/auditoria", "/patio", "/lotes", "/zonas/CF-01", "/tv")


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
    page.goto(f"{PANEL}/temperatura")
    counter = page.locator(".stat", has_text="lotes em quarentena").locator(".stat-value")
    expect(counter).to_have_text("—")
    expect(page.get_by_text("Sem resposta de: estoque")).to_be_visible()
    expect(page.locator("article.zone").first).to_contain_text("quarentena: sem resposta do estoque")
    page.goto(f"{PANEL}/torre")
    for step in ("3. Quarentena", "5. Qualidade"):
        expect(page.locator(".flow-step", has_text=step)).to_contain_text("sem resposta do serviço")
    expect(page.get_by_role("navigation").get_by_title("Sem resposta do serviço").first).to_be_visible()

    page.goto(f"{PANEL}/temperatura")
    expect(counter).to_have_text("—")
    # The service is back and no event arrives: the screen asks again by itself.
    page.unroute(holds)
    page.route(holds, answer(200, {"holds": []}))
    expect(counter).to_have_text("0", timeout=20_000)
    expect(page.get_by_text("Sem resposta de: estoque")).to_have_count(0)
    page.unroute(holds)


def test_the_report_never_calls_an_unchecked_domain_healthy(page):
    """The answer of the central says that the orders service is down: its row must not say "no failure"."""
    report = get(page, "/api/alerts/report?hours=24")
    report["services"] = [{**s, "status": "DOWN"} if s["name"] == "orders" else {**s, "status": "UP"} for s in report["services"]]
    page.route("**/api/alerts/report?*", answer(200, report))
    page.goto(f"{PANEL}/relatorio")
    row = page.locator("table.areas tbody tr")
    expect(row).to_have_count(8)
    expect(row.filter(has_text="Pedidos")).to_contain_text("Não conferido: serviço sem resposta")
    expect(page.get_by_text("Falta de notícia não quer dizer que está tudo bem")).to_be_visible()
    expect(row.filter(has_text="Auditoria")).not_to_contain_text("Não conferido")
    page.unroute("**/api/alerts/report?*")


def test_temperature_says_what_each_room_holds_and_which_front_depends_on_it(page):
    page.goto(f"{PANEL}/temperatura")
    fronts = page.locator("a.front")
    expect(fronts).to_have_count(4)
    for name in ("Armazenagem", "Separação e expedição", "Docas", "Caminhões no pátio"):
        expect(fronts.filter(has_text=name)).not_to_contain_text("sem resposta")
    kept = [b for b in get(page, "/api/lots?zone=CF-01")["balances"] if b["status"] in ("AVAILABLE", "QUARANTINE") and b["onHand"] > 0]
    orders = [o for o in get(page, "/api/orders?status=OPEN")["orders"] if any(p.startswith("CF-01-") for p in o["positions"])]
    room = page.locator("article.zone", has_text="CF-01").locator(".stakes")
    total = f"{sum(b['onHand'] for b in kept):,}".replace(",", ".")
    expect(room).to_contain_text(f"{total} un. de {len({b['ownerId'] for b in kept})} cliente")
    expect(room).to_contain_text(f"{len(orders)} pedido")
    # Without the stock the room must not look empty.
    page.route("**/api/lots*", DOWN)
    page.goto(f"{PANEL}/temperatura")
    expect(page.locator("article.zone", has_text="CF-01")).to_contain_text("Carga guardada: sem resposta")
    page.unroute("**/api/lots*")


def test_the_menu_is_aligned(page):
    """Every icon in one column, every label in another, rows of the same height, and the logo over them."""
    page.goto(f"{PANEL}/torre")
    links = page.locator(".side nav a")
    expect(links.last).to_be_visible()
    boxes = lambda sel: [b.bounding_box() for b in page.locator(sel).all()]  # noqa: E731
    icons, labels, rows = boxes(".side nav a .icon"), boxes(".side nav a .side-label"), boxes(".side nav a")
    logo = page.locator(".brand .icon").bounding_box()
    assert len({round(b["x"], 1) for b in icons + [logo]}) == 1, icons
    assert len({round(b["x"], 1) for b in labels}) == 1, labels
    assert len({round(b["height"], 1) for b in rows}) == 1, rows
    for icon, label in zip(icons, labels):
        assert abs((icon["y"] + icon["height"] / 2) - (label["y"] + label["height"] / 2)) <= 1, (icon, label)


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
