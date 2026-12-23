"""Acceptance test 1: the full scene through the panel, in a real browser (Chromium), with a real login at
Keycloak for each person. It is also the demonstration: scripts/demo.sh runs it and prints each step with
its time; with VIDEO_DIR set, the browser records the screen and pt-BR captions explain each step.

The browser enforces the panel's Content-Security-Policy as it is (nothing is bypassed): a script or style
refused by the policy, or an uncaught error in the page, fails the test."""

from __future__ import annotations

import os
import re
import shutil
import time
from datetime import datetime

import pytest
from playwright.sync_api import Page, expect, sync_playwright

import forward

pytestmark = pytest.mark.scene

PANEL = "http://localhost:3000"
API = "http://localhost:4000"
PASSWORDS = {"gestor.demo": "DEMO_MANAGER_PASSWORD", "qualidade.demo": "DEMO_QUALITY_PASSWORD", "operador.demo": "DEMO_OPERATOR_PASSWORD"}
VIDEO_DIR = os.environ.get("VIDEO_DIR")
SHOT_DIR = os.environ.get("SHOT_DIR")  # screenshots for the README, taken at the moments of the scene
PAUSE = float(os.environ.get("SCENE_PAUSE", "0"))  # extra seconds per caption, for the video
SIZE = {"width": 1280, "height": 720}

CAPTION_JS = """(text) => {
  let el = document.getElementById('torre-demo-caption');
  if (!el) {
    el = document.createElement('div');
    el.id = 'torre-demo-caption';
    Object.assign(el.style, {
      position: 'fixed', left: '50%', bottom: '24px', transform: 'translateX(-50%)', maxWidth: '88%',
      background: 'rgba(8, 10, 14, 0.88)', color: '#ffffff', border: '1px solid #3a4656', borderRadius: '8px',
      font: '600 19px/1.4 system-ui, sans-serif', padding: '12px 20px', textAlign: 'center',
      zIndex: '2147483647', pointerEvents: 'none',
    });
    document.body.appendChild(el);
  }
  el.textContent = text;
}"""


def step(text: str) -> None:
    print(f"[{datetime.now().strftime('%H:%M:%S')}] {text}", flush=True)


def say(page: Page, text: str, pause: float | None = None) -> None:
    step(text)
    page.evaluate(CAPTION_JS, text)
    page.wait_for_timeout(int(1000 * (PAUSE if pause is None else pause)))


def shot(page: Page, name: str, full_page: bool = False) -> None:
    """Saves a screenshot without the caption, when SHOT_DIR is set (scripts/demo.sh --screenshots)."""
    if not SHOT_DIR:
        return
    # The notices are only hidden for the picture: React owns those nodes, so they are never removed by hand.
    page.evaluate("() => { document.getElementById('torre-demo-caption')?.remove();"
                  " const t = document.querySelector('.toasts'); if (t) t.style.visibility = 'hidden'; window.scrollTo(0, 0); }")
    page.wait_for_timeout(300)
    page.screenshot(path=os.path.join(SHOT_DIR, f"{name}.png"), full_page=full_page)
    page.evaluate("() => { const t = document.querySelector('.toasts'); if (t) t.style.visibility = ''; }")
    step(f"   imagem: {name}.png")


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


def cf01(page: Page) -> dict:
    return next(z for z in get(page, "/api/zones")["zones"] if z["code"] == "CF-01")


def prepare(browser) -> None:
    """Starts from a clean warehouse: no open quarantine left by earlier tests, CF-01 normal."""
    ctx = browser.new_context(locale="pt-BR")
    page = ctx.new_page()
    login(page, "qualidade.demo")
    leftovers = get(page, "/api/holds?status=OPEN")["holds"]
    for h in leftovers:
        post(page, f"/api/holds/{h['holdId']}/decision",
             {"decision": "RELEASED", "justification": "Preparação da demonstração: estado inicial sem quarentena aberta."})
    ctx.close()
    ctx = browser.new_context(locale="pt-BR")
    page = ctx.new_page()
    login(page, "gestor.demo")
    post(page, "/api/simulator/commands", {"command": "normal"})
    wait_for("CF-01 normal e sem excursão aberta", lambda: (z := cf01(page))["status"] == "NORMAL" and not z["openExcursion"], 300, page)
    ctx.close()
    step(f"preparação: {len(leftovers)} quarentena(s) de testes anteriores liberada(s); galpão normal")


def test_01_full_scene_through_the_panel():
    forward.start()
    with sync_playwright() as p:
        browser = p.chromium.launch()
        prepare(browser)
        options = {"viewport": SIZE, "locale": "pt-BR", "timezone_id": os.environ.get("TZ", "America/Sao_Paulo")}
        if VIDEO_DIR:
            options |= {"record_video_dir": VIDEO_DIR, "record_video_size": SIZE}
        ctx = browser.new_context(**options)
        page = ctx.new_page()
        problems: list[str] = []
        page.on("pageerror", lambda e: problems.append(f"erro na página: {e}"))
        page.on("console", lambda m: problems.append(m.text) if m.type == "error" and ("Content Security Policy" in m.text or "Refused to" in m.text) else None)

        # 1. The manager watches the Torre live.
        login(page, "gestor.demo")
        already_blocked = {o["orderId"] for o in get(page, "/api/orders?status=BLOCKED")["orders"]}
        zone = page.locator("article.zone", has_text="CF-01")
        expect(zone.get_by_text("Normal").first).to_be_visible()
        expect(page.get_by_text("Ao vivo", exact=True)).to_be_visible()
        say(page, "1. O gestor acompanha a Torre ao vivo: câmaras, sensores, quarentenas e pedidos.", PAUSE + 1)

        # 2. Cooling failure in CF-01.
        page.get_by_role("button", name="Falha de refrigeração na CF-01").click()
        expect(page.get_by_text("Simulador: falha de refrigeração em CF-01")).to_be_visible()
        say(page, "2. Falha de refrigeração simulada na câmara fria CF-01. A faixa permitida é de 2 a 8 °C.")

        # 3. Out of range, then the excursion opens after the configured time.
        expect(zone.get_by_text("Fora da faixa").first).to_be_visible(timeout=180_000)
        say(page, "3. A temperatura passou de 8 °C. A excursão só abre depois de 30 s fora da faixa: um pico curto não dispara nada.")
        expect(zone.get_by_text("Excursão aberta").first).to_be_visible(timeout=90_000)
        excursion = cf01(page)["openExcursion"]
        assert excursion, "a API não mostra a excursão aberta"
        exc_id = excursion["excursionId"]

        # 4. Quarantine of the zone's lots and blocked orders.
        say(page, "4. Excursão aberta. O estoque coloca em quarentena os lotes da zona e bloqueia os pedidos que usam esses lotes.")
        holds = wait_for("quarentena aplicada", lambda: [h for h in get(page, "/api/holds?status=OPEN")["holds"] if h["excursionId"] == exc_id], 60, page)
        blocked = wait_for("pedidos bloqueados por esta excursão",
                           lambda: [o for o in get(page, "/api/orders?status=BLOCKED")["orders"]
                                    if o.get("blockCode") == "QUARANTINE" and o["orderId"] not in already_blocked], 60, page)
        zero = re.compile(r"^\s*0\s*$")
        expect(page.locator(".stat", has_text="lotes em quarentena").locator(".stat-value")).not_to_have_text(zero, timeout=30_000)
        expect(page.locator(".stat", has_text="pedidos bloqueados").locator(".stat-value")).not_to_have_text(zero, timeout=30_000)
        step(f"   {len(holds)} lote(s) em quarentena e {len(blocked)} pedido(s) bloqueado(s) pela excursão {exc_id}")
        page.wait_for_timeout(int(1000 * PAUSE))
        shot(page, "torre-excursao-aberta")
        if SHOT_DIR:
            tv = ctx.new_page()
            tv.goto(f"{PANEL}/tv")
            expect(tv.locator("section.tv-zone", has_text="CF-01").get_by_text("Excursão aberta")).to_be_visible(timeout=30_000)
            shot(tv, "modo-tv")
            tv.close()

        zone.get_by_role("link", name="Gráfico da zona").click()
        page.wait_for_url(f"{PANEL}/zonas/CF-01")
        expect(page.locator("svg.chart rect.exc").first).to_be_attached(timeout=30_000)
        shot(page, "zona-grafico")
        say(page, "O gráfico da zona mostra a faixa permitida (verde) e o período fora da faixa (vermelho).")

        # 5. Recovery: the excursion closes, no lot is released by that.
        page.get_by_role("navigation").get_by_role("link", name="Torre").click()
        page.get_by_role("button", name="Tudo normal").click()
        say(page, "5. A refrigeração volta. A excursão encerra depois de 30 s dentro da faixa, e nenhum lote é liberado por isso.")
        expect(zone.get_by_text("Normal").first).to_be_visible(timeout=300_000)
        still = [h for h in get(page, "/api/holds?status=OPEN")["holds"] if h["excursionId"] == exc_id]
        assert len(still) == len(holds), "o fim da excursão não pode liberar lote"
        say(page, f"Excursão encerrada. Os {len(still)} lotes continuam em quarentena: quem decide é a qualidade.")

        # 6. Quality releases one lot and rejects another, with a justification.
        logout(page)
        login(page, "qualidade.demo")
        page.get_by_role("navigation").get_by_role("link", name="Quarentena").click()
        cards = page.locator("article.hold")
        expect(cards.first).to_be_visible()
        count = cards.count()
        assert count >= 2, f"esperava pelo menos 2 lotes em quarentena, há {count}"
        shot(page, "quarentena")
        say(page, "6. A qualidade analisa cada lote com os dados da excursão. Liberar ou reprovar exige justificativa.")
        expect(cards.first.get_by_role("button", name="Liberar lote")).to_be_disabled()
        cards.first.locator("textarea").fill("Estudo de estabilidade cobre o pico registrado por este período. Lote liberado.")
        cards.first.get_by_role("button", name="Liberar lote").click()
        expect(cards).to_have_count(count - 1, timeout=30_000)
        cards.first.locator("textarea").fill("Produto termolábil sem estudo para esta faixa. Lote reprovado para descarte.")
        cards.first.get_by_role("button", name="Reprovar lote").click()
        expect(cards).to_have_count(count - 2, timeout=30_000)
        say(page, "Um lote liberado e outro reprovado, cada um com justificativa, o nome de quem decidiu e o horário.")

        # 7. The timeline: from the sensor to the decision.
        page.goto(f"{PANEL}/linha-do-tempo/{exc_id}")
        timeline = page.locator("ol.timeline")
        for label in ("Excursão aberta", "Quarentena aplicada", "Pedido mudou de estado", "Excursão encerrada"):
            expect(timeline.get_by_text(label, exact=True).first).to_be_visible(timeout=30_000)
        expect(timeline.get_by_text("Decisão da qualidade", exact=True)).to_have_count(2, timeout=60_000)
        shot(page, "linha-do-tempo", full_page=True)
        say(page, "7. A linha do tempo da excursão reúne tudo, do sensor à decisão, com quem fez o quê e quando.")
        page.mouse.wheel(0, 900)
        page.wait_for_timeout(int(1000 * PAUSE))

        # 8. The audit trail chain is verified.
        page.get_by_role("navigation").get_by_role("link", name="Auditoria").click()
        page.get_by_role("button", name="Verificar a cadeia agora").click()
        expect(page.get_by_text(re.compile(r"Cadeia íntegra: [\d.]+ registros conferidos"))).to_be_visible(timeout=90_000)
        shot(page, "auditoria-cadeia-integra")
        say(page, "8. A trilha de auditoria é encadeada por SHA-256: alterar ou apagar um registro é detectado no registro exato.")
        say(page, "TORRE · ambiente de demonstração com dados simulados.", PAUSE + 1)

        assert not problems, f"problemas no navegador: {problems}"
        video = page.video
        ctx.close()
        browser.close()
        if VIDEO_DIR and video:
            target = os.path.join(VIDEO_DIR, "cena-completa.webm")
            shutil.move(video.path(), target)
            step(f"vídeo gravado: {target}")


def test_02_tv_mode_without_login():
    """The TV mode (/tv) opens without login, shows the zones and the counters, has no control and asks the API
    only for its snapshot, without creating any cookie (docs/decisoes/0020-modo-tv.md)."""
    forward.start()
    with sync_playwright() as p:
        browser = p.chromium.launch()
        ctx = browser.new_context(viewport=SIZE, locale="pt-BR", timezone_id=os.environ.get("TZ", "America/Sao_Paulo"))
        page = ctx.new_page()
        requests: list[str] = []
        problems: list[str] = []
        page.on("request", lambda r: requests.append(r.url))
        page.on("pageerror", lambda e: problems.append(f"erro na página: {e}"))
        page.on("console", lambda m: problems.append(m.text) if m.type == "error" and ("Content Security Policy" in m.text or "Refused to" in m.text) else None)
        page.goto(f"{PANEL}/tv")
        for code in ("CF-01", "CF-02", "SECA"):
            expect(page.locator("section.tv-zone", has_text=code)).to_be_visible(timeout=30_000)
        expect(page.get_by_text("excursões abertas")).to_be_visible()
        expect(page.get_by_text("Ambiente de demonstração com dados simulados")).to_be_visible()
        controls = page.locator("button, input, textarea, select, form, a[href]").count()
        assert controls == 0, f"{controls} controle(s) no modo TV"
        # At least one refresh (every 5 s): wait for it, up to 15 s on a loaded machine.
        for _ in range(30):
            if len([u for u in requests if u.startswith(API)]) >= 2:
                break
            page.wait_for_timeout(500)
        api_calls = [u for u in requests if u.startswith(API)]
        assert len(api_calls) >= 2 and all(u == f"{API}/tv/snapshot" for u in api_calls), api_calls
        assert ctx.cookies() == [], f"o modo TV criou cookie: {ctx.cookies()}"
        assert not problems, f"problemas no navegador: {problems}"
        step(f"modo TV sem login: {page.locator('section.tv-zone').count()} zonas, {len(api_calls)} leituras do resumo, nenhum controle")
        ctx.close()
        browser.close()
