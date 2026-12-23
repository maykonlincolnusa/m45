"""The panel API (bff) used the way a browser uses it: login at Keycloak with authorization code + PKCE,
encrypted session cookie, panel Origin and anti-forgery token on every change, live events by SSE.

The browser reaches Keycloak at localhost:8180 and the panel API at localhost:4000. Inside the backend
network the same services are keycloak:8080 and bff:4000, so redirects are followed with that rewrite;
anything else in a redirect fails the test."""

from __future__ import annotations

import html
import json
import re
import socket
import time
from typing import Callable

import httpx
import pytest

from helpers import DEMO_USERS, env

BFF = "http://bff:4000"
WEB_ORIGIN = "http://localhost:3000"
KEYCLOAK_PUBLIC = "http://localhost:8180/realms/torre"
_PUBLIC_TO_INTERNAL = {"http://localhost:8180/": "http://keycloak:8080/", "http://localhost:4000/": f"{BFF}/"}


def internal(url: str) -> str:
    for public, inner in _PUBLIC_TO_INTERNAL.items():
        if url.startswith(public):
            return inner + url[len(public):]
    pytest.fail(f"redirecionamento para um endereço inesperado: {url}")


def login(client: httpx.Client, username: str, return_to: str = "/") -> httpx.Response:
    """Follows the redirects a browser follows; returns the callback response (redirect to the panel)."""
    r = client.get(f"{BFF}/auth/login", params={"returnTo": return_to})
    assert r.status_code == 302, f"/auth/login: {r.status_code} {r.text[:200]}"
    assert r.headers["location"].startswith(f"{KEYCLOAK_PUBLIC}/protocol/openid-connect/auth?"), r.headers["location"]
    page = client.get(internal(r.headers["location"]))
    assert page.status_code == 200, f"página de login do Keycloak: {page.status_code}"
    form = re.search(r'action="([^"]*/login-actions/authenticate[^"]*)"', page.text)
    assert form, "formulário de login não encontrado na página do Keycloak"
    r = client.post(internal(html.unescape(form.group(1))),
                    data={"username": username, "password": env(DEMO_USERS[username]), "credentialId": ""})
    assert r.status_code == 302, f"o Keycloak não aceitou o login de {username}: {r.status_code}"
    assert r.headers["location"].startswith("http://localhost:4000/auth/callback?"), r.headers["location"]
    callback = client.get(internal(r.headers["location"]))
    assert callback.status_code == 303, f"/auth/callback: {callback.status_code} {callback.text[:200]}"
    return callback


class Panel:
    """One person logged in to the panel API, with their own cookie jar (one browser each)."""

    def __init__(self, username: str, return_to: str = "/"):
        self.username = username
        self.client = httpx.Client(timeout=20, follow_redirects=False)
        self.callback = login(self.client, username, return_to)
        me = self.client.get(f"{BFF}/auth/me")
        assert me.status_code == 200, me.text
        self.me = me.json()
        self.csrf: str = self.me["csrfToken"]

    @property
    def cookie(self) -> str:
        return next(c.value for c in self.client.cookies.jar if c.name == "torre_session")

    def get(self, path: str, params: dict | None = None) -> httpx.Response:
        return self.client.get(f"{BFF}{path}", params=params)

    def post(self, path: str, body: dict | None = None, origin: str | None = WEB_ORIGIN, csrf: str | None = "own",
             **kwargs) -> httpx.Response:
        headers = dict(kwargs.pop("headers", {}))
        if origin is not None:
            headers["origin"] = origin
        if csrf is not None:
            headers["x-csrf-token"] = self.csrf if csrf == "own" else csrf
        if body is not None:
            kwargs["json"] = body
        return self.client.post(f"{BFF}{path}", headers=headers, **kwargs)

    def close(self) -> None:
        self.client.close()


class LiveStream:
    """The panel's live events as the browser's EventSource reads them. Plain socket and HTTP/1.0 (no
    chunked encoding), so the test controls every timeout without threads."""

    def __init__(self, cookie: str | None, last_event_id: str | None = None, origin: str = WEB_ORIGIN):
        self.sock = socket.create_connection(("bff", 4000), timeout=10)
        lines = ["GET /api/events HTTP/1.0", "Host: localhost:4000", "Accept: text/event-stream", f"Origin: {origin}"]
        if cookie:
            lines.append(f"Cookie: torre_session={cookie}")
        if last_event_id:
            lines.append(f"Last-Event-ID: {last_event_id}")
        self.sock.sendall(("\r\n".join(lines) + "\r\n\r\n").encode())
        self.buf = b""
        self.closed = False
        self.frames: list[dict] = []
        deadline = time.monotonic() + 10
        while b"\r\n\r\n" not in self.buf and not self.closed and time.monotonic() < deadline:
            self._recv(deadline)
        head, _, self.buf = self.buf.partition(b"\r\n\r\n")
        status, *header_lines = head.decode("latin-1").split("\r\n")
        self.status = int(status.split(" ")[1])
        self.headers = {k.strip().lower(): v.strip() for k, _, v in (h.partition(":") for h in header_lines)}
        self._parse()

    def _recv(self, deadline: float) -> None:
        self.sock.settimeout(max(0.05, min(1.0, deadline - time.monotonic())))
        try:
            data = self.sock.recv(65536)
        except TimeoutError:
            return
        if data:
            self.buf += data
        else:
            self.closed = True

    def _parse(self) -> list[dict]:
        new = []
        while b"\n\n" in self.buf:
            raw, _, self.buf = self.buf.partition(b"\n\n")
            frame: dict = {}
            for line in raw.decode("utf-8").split("\n"):
                if line and not line.startswith(":"):
                    field, _, value = line.partition(":")
                    frame[field] = value[1:] if value.startswith(" ") else value
            if "data" in frame:
                try:
                    frame["json"] = json.loads(frame["data"])
                except ValueError:
                    pass
            new.append(frame)
        self.frames += new
        return new

    def read(self, seconds: float) -> list[dict]:
        """Reads for up to `seconds` and returns the frames that arrived."""
        deadline = time.monotonic() + seconds
        new: list[dict] = []
        while time.monotonic() < deadline and not self.closed:
            self._recv(deadline)
            new += self._parse()
        return new

    def wait_for(self, what: str, predicate: Callable[[dict], bool], timeout: float = 30) -> dict:
        for f in self.frames:
            if predicate(f):
                return f
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline and not self.closed:
            for f in self.read(min(1.0, deadline - time.monotonic())):
                if predicate(f):
                    return f
        pytest.fail(f"evento ao vivo não chegou em {timeout:.0f} s: {what}; recebidos: {[f.get('event') for f in self.frames]}")

    def close(self) -> None:
        self.sock.close()


def user_action(f: dict, action: str, subject: str) -> bool:
    """A frame with the audit event of a person's action on a target."""
    e = f.get("json") or {}
    return f.get("event") == "torre.audit.user.action.v1" and e.get("subject") == subject and e.get("data", {}).get("action") == action
