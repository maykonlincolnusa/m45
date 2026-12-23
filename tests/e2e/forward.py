"""TCP forwarders inside the test container, so the browser uses the same addresses as a person on the
machine: localhost:3000 (panel), localhost:4000 (panel API) and localhost:8180 (Keycloak). Cookies, the
OIDC issuer and the allowed origins then match exactly, with nothing relaxed for the test."""

from __future__ import annotations

import socket
import threading

ROUTES = {3000: ("web", 3000), 4000: ("bff", 4000), 8180: ("keycloak", 8080)}


def _pipe(src: socket.socket, dst: socket.socket) -> None:
    try:
        while data := src.recv(65536):
            dst.sendall(data)
    except OSError:
        pass
    finally:
        for s in (src, dst):
            try:
                s.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass


def _listen(port: int) -> socket.socket:
    try:
        return socket.create_server(("::", port), family=socket.AF_INET6, dualstack_ipv6=True)
    except OSError:
        return socket.create_server(("127.0.0.1", port))


def _serve(server: socket.socket, target: tuple[str, int]) -> None:
    while True:
        client, _ = server.accept()
        try:
            upstream = socket.create_connection(target, timeout=10)
            upstream.settimeout(None)
        except OSError:
            client.close()
            continue
        threading.Thread(target=_pipe, args=(client, upstream), daemon=True).start()
        threading.Thread(target=_pipe, args=(upstream, client), daemon=True).start()


_started = False


def start() -> None:
    """Idempotent: every test of the session shares the same forwarders."""
    global _started
    if _started:
        return
    _started = True
    for port, target in ROUTES.items():
        threading.Thread(target=_serve, args=(_listen(port), target), daemon=True).start()
