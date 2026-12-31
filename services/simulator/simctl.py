"""Sends a command to the simulator's internal control API (runs inside the simulator container).

    python simctl.py status
    python simctl.py normal
    python simctl.py cooling-failure CF-01
    python simctl.py sensor-offline cf01-s2
    python simctl.py sensor-drift cf02-s1
    python simctl.py door-open CF-01
    python simctl.py truck-arrival [CAM-103]
    python simctl.py rush-hour
    python simctl.py reader-offline doca-02
"""

import json
import os
import sys
import urllib.error
import urllib.request

BASE = os.environ.get("SIMULATOR_URL", "http://127.0.0.1:8090")


def call(method: str, path: str, body: dict | None = None) -> tuple[int, dict]:
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method, headers={
        "X-Simulator-Secret": os.environ.get("SIMULATOR_CONTROL_SECRET", ""),
        "Content-Type": "application/json",
    })
    try:
        with urllib.request.urlopen(req, timeout=5) as resp:
            return resp.status, json.loads(resp.read())
    except urllib.error.HTTPError as exc:
        return exc.code, json.loads(exc.read() or b"{}")


def main(argv: list[str]) -> int:
    if not argv or argv[0] in ("-h", "--help"):
        print(__doc__)
        return 2
    if argv[0] == "status":
        status, body = call("GET", "/status")
    else:
        status, body = call("POST", "/commands", {"command": argv[0], "target": argv[1] if len(argv) > 1 else None})
    print(json.dumps(body, ensure_ascii=False, indent=2))
    return 0 if status == 200 else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
