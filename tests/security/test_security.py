"""Security tests: no data leaves through a port, route, error, header or network it should not
(docs/decisoes/0015). They run against the running stack, from inside the backend network, which is
the strongest position an attacker gets without breaking a container.

The host side (published ports, secrets in the logs) is checked by scripts/test.sh, which can see Docker."""

from __future__ import annotations

import asyncio
import base64
import hashlib
import hmac
import json
import socket
import uuid

import sys
from pathlib import Path

import httpx
import pytest

# Reuses the acceptance helpers (tokens, service URLs). No conftest.py here: tests/base already has one,
# and two top-level "conftest" modules would shadow each other.
sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "acceptance"))
from helpers import INVENTORY, ORDERS, TELEMETRY, auth, env, token  # noqa: E402
from alerts import ALERTS  # noqa: E402
from yard import YARD  # noqa: E402

AUDIT = "http://audit:8080"
BFF = "http://bff:4000"

pytestmark = pytest.mark.security

SIMULATOR = "http://simulator:8090"
KEYCLOAK = "http://keycloak:8080/realms/torre"
FAKE = str(uuid.uuid4())

# Every port open inside the backend network, per host, and why. Anything else fails the test.
EXPECTED_PORTS = {
    "postgres": {5432: "PostgreSQL (senha por serviço, um banco por serviço)"},
    # Known gap, closed in Etapa 7: Kafka and the admin API have no authentication yet (SASL).
    "redpanda": {9092: "Kafka (ainda sem SASL: lacuna conhecida)", 33145: "RPC interno do Redpanda",
                 9644: "API de administração, usada pelo kafka-init (ainda sem autenticação: lacuna conhecida)"},
    "mosquitto": {1883: "MQTT (usuário e ACL por dispositivo)"},
    "keycloak": {8080: "OIDC", 9000: "saúde e métricas do Keycloak"},
    "telemetry": {8080: "API interna (token obrigatório)"},
    "inventory": {8080: "API interna (token obrigatório)", 8081: "gRPC (só token do serviço de pedidos)"},
    "orders": {8080: "API interna (token obrigatório)"},
    "yard": {8080: "API interna do pátio (token obrigatório; mudança só para operator e manager)"},
    "alerts": {8080: "API interna da central (token obrigatório; o viewer só lê o quadro)"},
    "audit": {8080: "API interna da trilha (token obrigatório; busca e verificação só para quality e manager)"},
    "simulator": {8090: "controle do simulador (segredo compartilhado)"},
    "bff": {4000: "API do painel (sessão obrigatória em /api; testes em test_bff_security.py)"},
}

# Routes of each internal API. Unknown routes must look exactly like protected ones (401) without a token.
ROUTES = {
    TELEMETRY: [("GET", "/zones"), ("GET", "/zones/CF-01/readings"), ("GET", "/excursions"), ("GET", f"/excursions/{FAKE}"),
                ("GET", "/stats"), ("GET", "/rota-que-nao-existe"), ("POST", "/zones")],
    INVENTORY: [("GET", "/holds"), ("GET", f"/holds/{FAKE}"), ("POST", f"/holds/{FAKE}/decision"), ("GET", "/lots"),
                ("GET", f"/lots/{FAKE}"), ("GET", "/availability"), ("GET", "/flags"), ("GET", "/rota-que-nao-existe")],
    AUDIT: [("GET", "/verify"), ("GET", "/entries"), ("GET", "/entries/1"), ("GET", f"/timeline/{FAKE}"),
            ("GET", "/rota-que-nao-existe")],
    ORDERS: [("GET", "/orders"), ("GET", f"/orders/{FAKE}"), ("POST", "/orders"), ("POST", f"/orders/{FAKE}/pick"),
             ("POST", f"/orders/{FAKE}/ship"), ("GET", "/rota-que-nao-existe")],
    YARD: [("GET", "/yard"), ("GET", "/visits"), ("GET", f"/visits/{FAKE}"), ("GET", "/report"), ("POST", "/visits"),
           ("POST", f"/visits/{FAKE}/call"), ("POST", f"/visits/{FAKE}/step"), ("POST", f"/suggestions/{FAKE}/decision"),
           ("POST", "/docks/DOCA-01/status"), ("GET", "/rota-que-nao-existe")],
    ALERTS: [("GET", "/board"), ("GET", "/occurrences"), ("GET", f"/occurrences/{FAKE}"), ("GET", "/report"),
             ("POST", f"/occurrences/{FAKE}/acknowledge"), ("POST", f"/occurrences/{FAKE}/close"), ("GET", "/rota-que-nao-existe")],
}

LEAK_MARKERS = ["exception", "   at ", "stack", "npgsql", "system.", "microsoft.", "/app/", "/src/", "goroutine", "panic",
                "pgx", "sqlstate", "select ", "insert ", "postgres", "kestrel", "dotnet", "traceback", "password", "secret"]


def b64(data: bytes) -> str:
    return base64.urlsafe_b64encode(data).rstrip(b"=").decode()


def unb64(s: str) -> bytes:
    return base64.urlsafe_b64decode(s + "=" * (-len(s) % 4))


def assert_no_leak(r: httpx.Response, where: str) -> None:
    body = r.text.lower()
    found = [m for m in LEAK_MARKERS if m in body]
    assert not found, f"{where}: resposta {r.status_code} revela {found}: {r.text[:300]}"
    for h in ("server", "x-powered-by", "x-aspnet-version", "x-aspnetmvc-version"):
        assert h not in r.headers, f"{where}: cabeçalho {h}: {r.headers[h]}"


# ------------------------------------------------------------------ network surface

async def _open_ports(host: str, ports: range) -> list[int]:
    """A fixed pool of workers pulls ports from one iterator: memory does not grow with the range
    (one task per port for 65535 ports does not fit in the test container's 128 MiB). A closed port refuses at
    once. One that did not answer in time is asked again, more calmly: silence is not "closed", so in the end
    every port must have either opened or refused."""
    found: list[int] = []

    async def scan(wanted, workers: int, timeout: float) -> list[int]:
        silent: list[int] = []
        it = iter(wanted)

        async def worker() -> None:
            for port in it:
                try:
                    _, writer = await asyncio.wait_for(asyncio.open_connection(host, port), timeout)
                    writer.close()
                    found.append(port)
                except TimeoutError:
                    silent.append(port)
                except OSError:
                    pass
        await asyncio.gather(*(worker() for _ in range(workers)))
        return silent

    silent = await scan(ports, 400, 1.0)
    for workers, timeout in ((100, 2.0), (25, 4.0)):
        assert len(silent) <= 5000, f"{host}: {len(silent)} portas não responderam nem recusaram"
        silent = await scan(silent, workers, timeout)
    assert not silent, f"{host}: {len(silent)} portas não responderam nem recusaram: {sorted(silent)[:10]}"
    return sorted(found)


@pytest.mark.parametrize("host", sorted(EXPECTED_PORTS))
def test_only_expected_ports_are_open_inside_the_network(host):
    """Full TCP scan (1 to 65535) of each container, from inside the backend network."""
    open_ports = asyncio.run(_open_ports(host, range(1, 65536)))
    unexpected = sorted(set(open_ports) - set(EXPECTED_PORTS[host]))
    assert not unexpected, f"{host}: portas abertas fora da lista: {unexpected}"
    assert set(open_ports) == set(EXPECTED_PORTS[host]), f"{host}: esperado {sorted(EXPECTED_PORTS[host])}, aberto {open_ports}"


def test_the_panel_is_not_on_the_internal_network():
    """The panel only serves pages; the browser calls the bff. Nothing inside reaches the panel container."""
    with pytest.raises(OSError):
        socket.getaddrinfo("web", 3000)


def test_the_backend_network_has_no_route_to_the_internet():
    for target in (("1.1.1.1", 443), ("8.8.8.8", 53)):
        with pytest.raises(OSError):
            socket.create_connection(target, timeout=3).close()
    with pytest.raises(OSError):
        socket.getaddrinfo("example.com", 443)


# ------------------------------------------------------------------ authentication on every route

@pytest.mark.parametrize("base", sorted(ROUTES))
def test_every_route_needs_a_token_and_unknown_routes_look_the_same(base):
    for method, path in ROUTES[base]:
        r = httpx.request(method, base + path, json={} if method == "POST" else None, timeout=10)
        assert r.status_code == 401, f"{method} {base}{path} sem token: {r.status_code} {r.text[:200]}"
        assert_no_leak(r, f"{method} {base}{path}")


@pytest.mark.parametrize("base", [TELEMETRY, INVENTORY, ORDERS, YARD, ALERTS, AUDIT, BFF])
def test_health_is_anonymous_but_says_only_up_or_down(base):
    for path in ("/health/live", "/health/ready"):
        r = httpx.get(base + path, timeout=10)
        assert r.status_code == 200, r.text
        body = r.json()
        assert set(body) <= {"status", "checks"}
        assert set(body.get("checks", {}).values()) <= {"UP", "DOWN"}, body
        assert_no_leak(r, base + path)


def forged_tokens() -> dict[str, str]:
    """Tokens an attacker could build from a real one, without the provider's private key."""
    real = token("operador.demo")
    head, payload, sig = real.split(".")
    h, p = json.loads(unb64(head)), json.loads(unb64(payload))
    jwks = httpx.get(f"{KEYCLOAK}/protocol/openid-connect/certs", timeout=10).json()
    n = unb64(next(k for k in jwks["keys"] if k.get("alg") == "RS256")["n"])

    def enc(obj: dict) -> str:
        return b64(json.dumps(obj, separators=(",", ":")).encode())

    escalated = dict(p, roles=["operator", "quality", "manager"])
    none_head = dict(h, alg="none")
    hs_head = dict(h, alg="HS256")
    hs_input = f"{enc(hs_head)}.{enc(escalated)}".encode()
    return {
        "perfil alterado, assinatura original": f"{head}.{enc(escalated)}.{sig}",
        "alg none": f"{enc(none_head)}.{enc(escalated)}.",
        "alg none com assinatura": f"{enc(none_head)}.{enc(escalated)}.{sig}",
        "HS256 com a chave pública como segredo": f"{hs_input.decode()}.{b64(hmac.new(n, hs_input, hashlib.sha256).digest())}",
        "kid trocado": f"{enc(dict(h, kid='outra-chave'))}.{payload}.{sig}",
        "emissor trocado": f"{head}.{enc(dict(p, iss='http://atacante/realms/torre'))}.{sig}",
        "vencido (exp no passado)": f"{head}.{enc(dict(p, exp=1))}.{sig}",
        "assinatura truncada": f"{head}.{payload}.{sig[:-8]}",
        "lixo": "abc.def.ghi",
    }


PROTECTED = [(TELEMETRY, "/zones"), (INVENTORY, "/holds"), (ORDERS, "/orders"), (YARD, "/yard"), (ALERTS, "/board"), (AUDIT, "/verify")]


@pytest.mark.parametrize("base,path", PROTECTED)
def test_forged_tokens_are_refused(base, path):
    for name, forged in forged_tokens().items():
        r = httpx.get(base + path, headers={"Authorization": f"Bearer {forged}"}, timeout=10)
        assert r.status_code == 401, f"{base}{path} aceitou token forjado ({name}): {r.status_code}"
        assert_no_leak(r, f"{base}{path} ({name})")
    for scheme in ("Basic b3BlcmFkb3I6c2VuaGE=", "Bearer", "bearer " + token("operador.demo")[:20], token("operador.demo")):
        r = httpx.get(base + path, headers={"Authorization": scheme}, timeout=10)
        assert r.status_code == 401, f"{base}{path} aceitou Authorization={scheme[:20]}...: {r.status_code}"


def service_token() -> str:
    r = httpx.post(f"{KEYCLOAK}/protocol/openid-connect/token", timeout=10, data={
        "grant_type": "client_credentials", "client_id": "torre-orders", "client_secret": env("OIDC_ORDERS_CLIENT_SECRET")})
    assert r.status_code == 200, r.text
    return r.json()["access_token"]


@pytest.mark.parametrize("base,path", PROTECTED)
def test_the_service_token_does_not_open_the_panel_apis(base, path):
    """The orders service identity is valid only for the inventory gRPC (wrong audience everywhere else)."""
    r = httpx.get(base + path, headers={"Authorization": f"Bearer {service_token()}"}, timeout=10)
    assert r.status_code in (401, 403), f"{base}{path} aceitou o token de serviço: {r.status_code}"


def grpc_call(method: str, bearer: str | None) -> httpx.Response:
    """One unary gRPC call over plain HTTP/2 (h2c), with an empty request message."""
    headers = {"content-type": "application/grpc", "te": "trailers"}
    if bearer:
        headers["authorization"] = f"Bearer {bearer}"
    with httpx.Client(http1=False, http2=True, timeout=10) as client:
        return client.post(f"http://inventory:8081/torre.inventory.v1.StockService/{method}", headers=headers,
                           content=b"\x00\x00\x00\x00\x00")


def grpc_status(r: httpx.Response) -> str | None:
    return r.headers.get("grpc-status") or (r.extensions.get("trailers") or {}).get("grpc-status")


@pytest.mark.parametrize("method", ["ReserveStock", "ReleaseReservation", "ConfirmShipment"])
def test_grpc_accepts_only_the_orders_service(method):
    for who, bearer in (("sem token", None), ("usuário gestor", token("gestor.demo")),
                        ("usuário operador", token("operador.demo")), ("token forjado", forged_tokens()["perfil alterado, assinatura original"])):
        r = grpc_call(method, bearer)
        refused = r.status_code in (401, 403) or grpc_status(r) in ("16", "7")
        assert refused, f"{method} aceitou {who}: HTTP {r.status_code}, grpc-status {grpc_status(r)}"
    # With the service identity the call is authorized and fails only on validation (empty request).
    r = grpc_call(method, service_token())
    assert r.status_code == 200 and grpc_status(r) == "3", f"{method} com o token do serviço: {r.status_code} {grpc_status(r)}"


# ------------------------------------------------------------------ hostile input

HOSTILE_STRINGS = ["' OR '1'='1", "'; DROP TABLE orders; --", "\" OR 1=1 --", "%27%20OR%201%3D1", "../../../../etc/passwd",
                   "<script>alert(1)</script>", "${jndi:ldap://x/a}", "{{7*7}}", "\u0000", "\u202e", "A" * 5000]


def test_sql_injection_in_queries_returns_nothing_extra():
    h = auth()
    total = len(httpx.get(f"{INVENTORY}/lots", headers=h, timeout=10).json()["balances"])
    for s in HOSTILE_STRINGS[:4]:
        r = httpx.get(f"{INVENTORY}/lots", params={"q": s}, headers=h, timeout=10)
        assert r.status_code in (200, 400), (s, r.status_code)
        if r.status_code == 200:
            assert len(r.json()["balances"]) < total, f"busca {s!r} devolveu todo o estoque"
        assert_no_leak(r, f"/lots?q={s!r}")
        for base, path, key in ((ORDERS, "/orders", "status"), (INVENTORY, "/holds", "zone"), (TELEMETRY, "/excursions", "zone"),
                                (YARD, "/visits", "status"), (YARD, "/visits", "before"), (YARD, "/report", "hours"),
                                (ALERTS, "/occurrences", "status"), (ALERTS, "/occurrences", "before"), (ALERTS, "/report", "hours")):
            r = httpx.get(base + path, params={key: s}, headers=h, timeout=10)
            assert r.status_code in (200, 400), (base, path, s, r.status_code)
            assert_no_leak(r, f"{base}{path}?{key}={s!r}")


def test_hostile_bodies_get_a_clean_4xx():
    h = {**auth("operador.demo"), "content-type": "application/json"}
    good = {"ownerId": "DEP-ALFA", "dockCode": "DOCA-01", "destination": {"city": "Cidade", "state": "RJ", "ibgeCode": 3304557},
            "lines": [{"productSku": "AM-GAST-20", "quantity": 1}]}
    bodies = {
        "JSON quebrado": b'{"ownerId": "DEP-ALFA", ',
        "não é JSON": b"<xml/>",
        "lista no lugar de objeto": b"[]",
        "tipo trocado": json.dumps({**good, "lines": "muitas"}).encode(),
        "número gigante": json.dumps({**good, "lines": [{"productSku": "AM-GAST-20", "quantity": 10**30}]}).encode(),
        "campo desconhecido": json.dumps({**good, "isAdmin": True}).encode(),
        "acima do limite (70 KB)": json.dumps({**good, "x": "A" * 70_000}).encode(),
        "aninhamento profundo": b'{"a":' * 2000 + b"1" + b"}" * 2000,
    }
    for s in HOSTILE_STRINGS:
        bodies[f"cidade {s[:12]!r}"] = json.dumps({**good, "destination": {**good["destination"], "city": s}}).encode()
        bodies[f"depositante {s[:12]!r}"] = json.dumps({**good, "ownerId": s}).encode()
    for name, body in bodies.items():
        r = httpx.post(f"{ORDERS}/orders", headers=h, content=body, timeout=15)
        if r.status_code == 201:
            # A harmless string accepted as a city must come back as plain data, then the order is cancelled.
            created = r.json()["order"]
            assert name.startswith("cidade"), f"{name}: aceito ({r.status_code})"
            assert created["destination"]["city"] in [s for s in HOSTILE_STRINGS], created
            httpx.post(f"{ORDERS}/orders/{created['orderId']}/cancel", headers=h, timeout=10)
            continue
        assert 400 <= r.status_code < 500, f"{name}: {r.status_code} {r.text[:200]}"
        assert_no_leak(r, f"POST /orders ({name})")
    r = httpx.post(f"{INVENTORY}/holds/{FAKE}/decision", headers={**auth("qualidade.demo"), "content-type": "application/json"},
                   content=json.dumps({"decision": "RELEASED", "justification": "texto válido\u0000\u001b[2J"}), timeout=10)
    assert r.status_code == 400, r.text


def test_the_yard_refuses_hostile_bodies_without_detail():
    h = {**auth("operador.demo"), "content-type": "application/json"}
    good = {"vehicleCode": "CAM-999999", "vehicleType": "TRUCK", "capacityKg": 14000, "refrigerated": False, "operation": "UNLOAD",
            "carrierCode": "TRN-01", "ownerId": "DEP-ALFA", "orderNumber": "", "justification": "Leitor da portaria sem sinal."}
    bodies = {
        "JSON quebrado": b'{"vehicleCode": ', "não é JSON": b"<xml/>", "lista": b"[]", "vazio": b"", "dois objetos": json.dumps(good).encode() * 2,
        "número gigante": json.dumps({**good, "capacityKg": 10**30}).encode(), "capacidade negativa": json.dumps({**good, "capacityKg": -1}).encode(),
        "campo a mais": json.dumps({**good, "status": "RELEASED"}).encode(), "chegada no passado": json.dumps({**good, "arrivedAt": "2020-01-01T00:00:00Z"}).encode(),
        "placa": json.dumps({**good, "vehicleCode": "ABC1D23"}).encode(), "acima do limite (70 KB)": json.dumps({**good, "x": "A" * 70_000}).encode(),
        "aninhamento profundo": b'{"a":' * 2000 + b"1" + b"}" * 2000, "não é UTF-8": b'{"vehicleCode":"\xff"}',
    }
    for s in HOSTILE_STRINGS:
        for field in ("vehicleCode", "vehicleType", "carrierCode", "ownerId", "orderNumber", "operation"):
            bodies[f"{field} {s[:12]!r}"] = json.dumps({**good, field: s}).encode()
    for s in ("\u0000" * 12, "motivo \u001b[2J com escape", "motivo \u202e invertido", "x" * 501, " " * 40):
        bodies[f"justificativa {s[:14]!r}"] = json.dumps({**good, "justification": s}).encode()
    for name, body in bodies.items():
        r = httpx.post(f"{YARD}/visits", headers=h, content=body, timeout=15)
        assert 400 <= r.status_code < 500, f"{name}: {r.status_code} {r.text[:200]}"
        assert_no_leak(r, f"POST /visits ({name})")
    r = httpx.post(f"{YARD}/visits", headers={**h, "content-type": "text/plain"}, content=json.dumps(good), timeout=10)
    assert r.status_code == 415, r.text
    for path, body in ((f"/visits/{FAKE}/call", {"dockCode": "' OR 1=1", "justification": ""}), (f"/visits/{FAKE}/step", {"step": "' OR 1=1", "dockCode": "", "justification": "x" * 20}),
                       ("/visits/1 OR 1=1/call", {"dockCode": "DOCA-01", "justification": ""}), (f"/suggestions/{FAKE}/decision", {"decision": "EXPIRED", "justification": ""})):
        r = httpx.post(f"{YARD}{path}", headers=h, json=body, timeout=10)
        assert r.status_code in (400, 404), f"{path}: {r.status_code} {r.text[:200]}"
        assert_no_leak(r, f"POST {path}")
    assert not any(v["vehicleCode"] == "CAM-999999" for v in httpx.get(f"{YARD}/yard", headers=h, timeout=10).json()["visits"])


def test_only_operation_and_management_change_the_yard():
    """The profile is checked by the service itself, not only by the panel API."""
    changes = [("/visits", {}), (f"/visits/{FAKE}/call", {}), (f"/visits/{FAKE}/step", {}), (f"/suggestions/{FAKE}/decision", {})]
    for path, body in changes:
        r = httpx.post(f"{YARD}{path}", headers=auth("qualidade.demo"), json=body, timeout=10)
        assert r.status_code == 403, f"{path} com o perfil quality: {r.status_code}"
        assert_no_leak(r, path)
    for user in ("qualidade.demo", "operador.demo"):
        r = httpx.post(f"{YARD}/docks/DOCA-01/status", headers=auth(user), json={}, timeout=10)
        assert r.status_code == 403, f"bloquear doca com {user}: {r.status_code}"


def test_control_characters_and_terminal_escapes_are_refused():
    h = {**auth("operador.demo"), "content-type": "application/json"}
    body = {"ownerId": "DEP-ALFA", "dockCode": "DOCA-01", "lines": [{"productSku": "AM-GAST-20", "quantity": 1}],
            "destination": {"city": "Cidade\u001b[31m\u0007", "state": "RJ", "ibgeCode": 3304557}}
    r = httpx.post(f"{ORDERS}/orders", headers=h, json=body, timeout=10)
    assert r.status_code == 400, r.text


def test_oversized_headers_and_odd_requests_do_not_break_the_services():
    h = auth()
    for base in (TELEMETRY, INVENTORY, ORDERS, YARD):
        r = httpx.get(base + "/health/live", headers={"X-Lixo": "A" * 70_000}, timeout=10)
        assert r.status_code in (400, 413, 431), f"{base}: cabeçalho de 70 KB -> {r.status_code}"
        for path in ("/%2e%2e/%2e%2e/etc/passwd", "/..;/..;/etc/passwd", "/orders/%00", "/" + "a" * 8000):
            r = httpx.get(base + path, headers=h, timeout=10)
            assert r.status_code in (400, 401, 404, 405, 414, 431), f"{base}{path[:30]}: {r.status_code}"
            assert "root:" not in r.text
            assert_no_leak(r, f"{base}{path[:30]}")
        r = httpx.request("TRACE", base + "/health/live", timeout=10)
        assert r.status_code in (401, 404, 405), f"{base} TRACE: {r.status_code}"
        assert httpx.get(base + "/health/ready", timeout=10).status_code == 200, f"{base} caiu depois das requisições hostis"


def test_ids_that_are_not_uuids_are_refused_without_detail():
    h = auth()
    for base, path in ((ORDERS, "/orders/1 OR 1=1"), (INVENTORY, "/holds/'; select 1; --"), (TELEMETRY, "/excursions/x' OR 'a'='a"), (YARD, "/visits/x' OR 'a'='a"), (ALERTS, "/occurrences/x' OR 'a'='a")):
        r = httpx.get(base + path, headers=h, timeout=10)
        assert r.status_code in (400, 404), f"{base}{path}: {r.status_code}"
        assert_no_leak(r, base + path)


def test_simulator_control_needs_its_secret():
    for headers in ({}, {"X-Simulator-Secret": "errado"}, {"X-Simulator-Secret": ""}):
        r = httpx.post(f"{SIMULATOR}/commands", json={"command": "normal", "target": None}, headers=headers, timeout=5)
        assert r.status_code in (401, 403), f"simulador aceitou {headers}: {r.status_code}"
        assert_no_leak(r, "simulador")


def test_audit_search_refuses_hostile_parameters_without_detail():
    h = auth("qualidade.demo")
    for params in ({"q": "' OR 1=1 --"}, {"q": "%_%"}, {"q": "\u001b[2J"}, {"q": "A" * 500}, {"type": "x; drop"},
                   {"correlationId": "1 OR 1=1"}, {"outcome": "ANY"}, {"before": "-1"}, {"limit": "100000"},
                   {"parametro": "x"}):
        r = httpx.get(f"{AUDIT}/entries", params=params, headers=h, timeout=10)
        assert r.status_code in (200, 400), (params, r.status_code)
        if r.status_code == 200:
            assert r.json()["entries"] == [], f"{params} devolveu registros"
        assert_no_leak(r, f"/entries {params}")
    r = httpx.get(f"{AUDIT}/entries/1%20OR%201=1", headers=h, timeout=10)
    assert r.status_code == 400
    assert_no_leak(r, "/entries/<injeção>")
