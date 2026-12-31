"""The panel (web) as a browser receives it: production build, Content-Security-Policy with a new nonce on
every request, security headers, nothing of the development server, no source maps, the demonstration
banner on the page. The panel is only on the edge network, so scripts/test.sh runs this file in a
container attached to that network (marker web)."""

import re

import httpx
import pytest

pytestmark = pytest.mark.web

WEB = "http://web:3000"
DEV_MARKERS = ("webpack-hmr", "__nextDevClientId", "react-refresh", "/_next/static/development", "turbopack-hmr", "__NEXT_DEV")
LEAK_MARKERS = ("node_modules", "/app/", "stack", "exception", "traceback", "password", "secret")


def csp_of(r: httpx.Response) -> dict[str, str]:
    parts = [p.strip() for p in r.headers["content-security-policy"].split(";") if p.strip()]
    return {p.split(" ", 1)[0]: p.split(" ", 1)[1] if " " in p else "" for p in parts}


def nonce_of(csp: dict[str, str]) -> str:
    m = re.search(r"'nonce-([^']+)'", csp["script-src"])
    assert m, csp["script-src"]
    return m.group(1)


def test_pages_come_from_the_production_build_with_a_new_nonce_per_request():
    a = httpx.get(f"{WEB}/torre", timeout=15)
    b = httpx.get(f"{WEB}/torre", timeout=15)
    assert a.status_code == 200 and a.headers["content-type"].startswith("text/html")
    csp = csp_of(a)
    nonce = nonce_of(csp)
    assert nonce != nonce_of(csp_of(b)), "o nonce precisa mudar a cada requisição"
    assert "'unsafe-inline'" not in csp["script-src"] and "'unsafe-eval'" not in csp["script-src"]
    assert "'unsafe-inline'" not in csp["style-src"]
    assert csp["frame-ancestors"] == "'none'" and csp["object-src"] == "'none'" and csp["base-uri"] == "'none'"
    assert csp["connect-src"] == "'self' http://localhost:4000"
    scripts = re.findall(r"<script\b[^>]*>", a.text)
    assert scripts
    for tag in scripts:
        assert f'nonce="{nonce}"' in tag, f"script sem o nonce da requisição: {tag[:120]}"
    for marker in DEV_MARKERS:
        assert marker not in a.text, f"vestígio do modo de desenvolvimento: {marker}"
    assert "Ambiente de demonstração com dados simulados" in a.text


@pytest.mark.parametrize("path", ["/torre", "/patio", "/patio/00000000-0000-4000-8000-000000000000", "/quarentena", "/auditoria", "/tv",
                                  "/rota-que-nao-existe", "/health/live"])
def test_security_headers_on_every_answer_and_nothing_about_the_software(path):
    r = httpx.get(WEB + path, timeout=15)
    assert r.headers.get("x-frame-options") == "DENY"
    assert r.headers.get("x-content-type-options") == "nosniff"
    assert r.headers.get("referrer-policy") == "no-referrer"
    for h in ("x-powered-by", "server"):
        assert h not in r.headers, f"{path}: cabeçalho {h}"
    if path == "/rota-que-nao-existe":
        assert r.status_code == 404
        assert not [m for m in LEAK_MARKERS if m in r.text.lower()]


def test_no_source_maps_are_published():
    html = httpx.get(f"{WEB}/torre", timeout=15).text
    srcs = re.findall(r'<script[^>]+src="(/_next/static/[^"]+\.js)"', html)
    assert srcs
    for src in srcs[:5]:
        js = httpx.get(WEB + src, timeout=15)
        assert js.status_code == 200
        assert "sourceMappingURL" not in js.text
        assert httpx.get(WEB + src + ".map", timeout=15).status_code == 404


def test_health_says_only_up():
    r = httpx.get(f"{WEB}/health/live", timeout=15)
    assert r.status_code == 200 and r.json() == {"status": "UP"}


def test_the_tv_mode_page_has_no_control_and_the_same_protections():
    """/tv is read-only and opens without login: the page carries no form, field or button, keeps the CSP with
    a nonce and the demonstration banner, and reads only the TV snapshot (docs/decisoes/0020-modo-tv.md)."""
    r = httpx.get(f"{WEB}/tv", timeout=15)
    assert r.status_code == 200 and r.headers["content-type"].startswith("text/html")
    nonce = nonce_of(csp_of(r))
    for tag in ("<form", "<input", "<textarea", "<select", "<button"):
        assert tag not in r.text, f"controle {tag} na página do modo TV"
    assert "Ambiente de demonstração com dados simulados" in r.text
    assert "Modo TV" in r.text
    for script in re.findall(r"<script\b[^>]*>", r.text):
        assert f'nonce="{nonce}"' in script, script[:120]
    assert not any(m in r.text for m in DEV_MARKERS)
