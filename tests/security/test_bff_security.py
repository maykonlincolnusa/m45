"""Security tests of the panel API (bff), the only application port a browser reaches (docs/decisoes/0015).
Nothing leaves without a session; a change needs the panel's origin and the session's anti-forgery token;
the cookie cannot be forged, altered or swapped; tokens never reach the browser; no open redirect; no
software detail in errors or headers; limits on live streams and on login attempts.

The login rate limit test is the last one in this file: after it, logins from this container wait a minute."""

from __future__ import annotations

import sys
import uuid
from pathlib import Path

import httpx
import pytest

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "acceptance"))
from panel import BFF, WEB_ORIGIN, LiveStream, Panel  # noqa: E402
from test_security import assert_no_leak  # noqa: E402

pytestmark = pytest.mark.security

FAKE = str(uuid.uuid4())
EVIL = "https://evil.example"
SECURITY_HEADERS = {"content-security-policy", "x-content-type-options", "x-frame-options", "referrer-policy",
                    "cache-control", "cross-origin-resource-policy", "permissions-policy"}
API_ROUTES = [("GET", "/api/zones"), ("GET", "/api/zones/CF-01/readings"), ("GET", "/api/excursions"), ("GET", "/api/lots"),
              ("GET", "/api/holds"), ("GET", "/api/orders"), ("GET", "/api/flags"), ("GET", f"/api/timeline/{FAKE}"),
              ("GET", "/api/audit/entries"), ("GET", "/api/simulator/status"), ("GET", "/api/events"),
              ("GET", "/api/alerts/board"), ("GET", "/api/alerts/occurrences"), ("GET", f"/api/alerts/occurrences/{FAKE}"),
              ("GET", "/api/alerts/report"), ("POST", f"/api/alerts/occurrences/{FAKE}/acknowledge"),
              ("POST", f"/api/alerts/occurrences/{FAKE}/close"),
              ("GET", "/api/yard"), ("GET", "/api/yard/visits"), ("GET", f"/api/yard/visits/{FAKE}"), ("GET", "/api/yard/report"),
              ("POST", "/api/yard/visits"), ("POST", f"/api/yard/visits/{FAKE}/call"), ("POST", f"/api/yard/visits/{FAKE}/step"),
              ("POST", f"/api/yard/suggestions/{FAKE}/decision"), ("POST", "/api/yard/docks/DOCA-01/status"),
              ("POST", f"/api/holds/{FAKE}/decision"), ("POST", f"/api/orders/{FAKE}/ship"), ("POST", "/api/simulator/commands"),
              ("POST", "/api/audit/verify"), ("GET", "/api/rota-que-nao-existe"), ("POST", "/api/rota-que-nao-existe")]


@pytest.fixture(scope="module")
def quality():
    p = Panel("qualidade.demo")
    yield p
    p.close()


def headers_are_safe(r: httpx.Response, where: str) -> None:
    missing = SECURITY_HEADERS - set(r.headers)
    assert not missing, f"{where}: faltam cabeçalhos {missing}"
    assert r.headers["x-frame-options"] == "DENY" and r.headers["x-content-type-options"] == "nosniff"
    assert_no_leak(r, where)


def test_without_a_session_every_api_route_is_401_and_unknown_routes_look_the_same():
    bodies = set()
    for method, path in API_ROUTES:
        r = httpx.request(method, BFF + path, json={} if method == "POST" else None, headers={"origin": WEB_ORIGIN}, timeout=10)
        assert r.status_code == 401, f"{method} {path} sem sessão: {r.status_code} {r.text[:200]}"
        headers_are_safe(r, f"{method} {path}")
        bodies.add(r.text)
    assert len(bodies) == 1, bodies


def test_cors_answers_only_the_panel_origin():
    preflight = {"access-control-request-method": "POST", "access-control-request-headers": "content-type,x-csrf-token"}
    evil = httpx.options(f"{BFF}/api/holds/{FAKE}/decision", headers={"origin": EVIL, **preflight}, timeout=10)
    assert "access-control-allow-origin" not in evil.headers
    assert "access-control-allow-credentials" not in evil.headers
    ok = httpx.options(f"{BFF}/api/holds/{FAKE}/decision", headers={"origin": WEB_ORIGIN, **preflight}, timeout=10)
    assert ok.headers["access-control-allow-origin"] == WEB_ORIGIN
    assert ok.headers["access-control-allow-credentials"] == "true"
    assert set(ok.headers["access-control-allow-methods"].replace(" ", "").split(",")) == {"GET", "POST"}
    null = httpx.get(f"{BFF}/health/live", headers={"origin": "null"}, timeout=10)
    assert "access-control-allow-origin" not in null.headers


def test_a_change_needs_the_panel_origin_and_this_sessions_anti_forgery_token(quality):
    url = f"/api/holds/{FAKE}/decision"
    body = {"decision": "RELEASED", "justification": "Tentativa vinda de fora do painel."}
    other = Panel("operador.demo")
    try:
        attempts = {
            "sem Origin": quality.post(url, body, origin=None),
            "Origin de outro site": quality.post(url, body, origin=EVIL),
            "Origin null": quality.post(url, body, origin="null"),
            "sem token": quality.post(url, body, csrf=None),
            "token errado": quality.post(url, body, csrf="x" * 43),
            "token de outra sessão": quality.post(url, body, csrf=other.csrf),
            # A cross-site HTML form can send a simple POST with the cookie, but never this origin and header.
            "formulário de outro site": quality.client.post(BFF + url, data={"decision": "RELEASED"}, headers={"origin": EVIL}),
        }
    finally:
        other.close()
    for what, r in attempts.items():
        assert r.status_code == 403, f"{what}: {r.status_code} {r.text[:200]}"
        headers_are_safe(r, what)


def test_the_session_cookie_cannot_be_forged_altered_or_swapped(quality):
    real = quality.cookie
    flipped = real[:20] + ("A" if real[20] != "A" else "B") + real[21:]
    login_cookie = httpx.get(f"{BFF}/auth/login", timeout=10).cookies.get("torre_login")
    assert login_cookie
    for what, value in {"inventado": "a" * 120, "alterado": flipped, "truncado": real[:-10], "cookie de login": login_cookie,
                        "vazio": "", "não base64": "{\"v\":1,\"roles\":[\"manager\"]}"}.items():
        r = httpx.get(f"{BFF}/api/zones", headers={"cookie": f"torre_session={value}"}, timeout=10)
        assert r.status_code == 401, f"cookie {what}: {r.status_code}"
    assert httpx.get(f"{BFF}/api/zones", headers={"cookie": f"torre_session={real}"}, timeout=10).status_code == 200


def test_tokens_never_reach_the_browser(quality):
    me = quality.get("/auth/me")
    assert set(me.json()) == {"user", "csrfToken", "expiresAt"}
    for r in (me, quality.callback):
        assert "eyJ" not in r.text and "eyJ" not in str(r.headers), "algo com cara de JWT chegou ao navegador"


@pytest.mark.parametrize("return_to", [f"{EVIL}/x", "//evil.example/x", "/\\evil.example", "javascript:alert(1)"])
def test_no_open_redirect_after_login(return_to):
    p = Panel("operador.demo", return_to)
    try:
        assert p.callback.headers["location"] == f"{WEB_ORIGIN}/"
    finally:
        p.close()


def test_errors_and_hostile_input_reveal_nothing(quality):
    cases = [
        ("GET", "/api/lots?q=%1b%5b2J", None, 400),
        ("GET", "/api/lots?zone=CF-01%27%20OR%201=1", None, 400),
        ("GET", "/api/holds?status=../../etc/passwd", None, 400),
        ("GET", "/api/orders/1%20OR%201=1", None, 400),
        ("GET", "/api/audit/entries?limit=999999", None, 400),
        ("GET", "/api/yard/visits?before=1%27--", None, 400),
        ("GET", "/api/alerts/occurrences?status=TODAS", None, 400),
        ("GET", "/api/alerts/occurrences/..%2f..%2fboard", None, 400),
        ("GET", "/api/yard/visits/..%2f..%2fdocks", None, 400),
        ("POST", f"/api/holds/{FAKE}/decision", b"{nao e json", 400),
        ("POST", f"/api/holds/{FAKE}/decision", b"{\"decision\":\"RELEASED\",\"justification\":\"" + b"a" * 70_000 + b"\"}", 413),
        ("POST", f"/api/holds/{FAKE}/decision", b"decision=RELEASED", 415),
    ]
    for method, path, raw, expected in cases:
        headers = {"origin": WEB_ORIGIN, "x-csrf-token": quality.csrf}
        if raw is not None:
            headers["content-type"] = "application/x-www-form-urlencoded" if expected == 415 else "application/json"
        r = quality.client.request(method, BFF + path, content=raw, headers=headers)
        assert r.status_code == expected, f"{method} {path}: {r.status_code} {r.text[:200]}"
        headers_are_safe(r, f"{method} {path}")


def test_live_stream_needs_a_session_and_each_session_gets_at_most_three(quality):
    assert LiveStream(None).status == 401
    streams = [LiveStream(quality.cookie) for _ in range(3)]
    try:
        assert [s.status for s in streams] == [200, 200, 200]
        fourth = LiveStream(quality.cookie)
        assert fourth.status == 429
        fourth.close()
    finally:
        for s in streams:
            s.close()
    again = LiveStream(quality.cookie)
    again.close()
    assert again.status == 200, "o servidor não liberou as conexões fechadas"


def test_login_attempts_are_limited_and_forwarded_headers_do_not_reset_the_limit():
    codes = []
    for i in range(25):
        spoof = f"10.9.{i}.{i}"
        r = httpx.get(f"{BFF}/auth/login", headers={"x-forwarded-for": spoof, "x-real-ip": spoof}, timeout=10)
        codes.append(r.status_code)
        if r.status_code == 429:
            headers_are_safe(r, "429 do login")
    assert 429 in codes, codes
