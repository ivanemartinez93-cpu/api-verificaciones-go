"""Exercise the disposable Go API using synthetic records."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import subprocess
from time import monotonic, sleep
from urllib.error import HTTPError, URLError
from urllib.request import build_opener, ProxyHandler, Request
from uuid import uuid4

BASE = "http://127.0.0.1:18956"
OPENER = build_opener(ProxyHandler({}))


def send(method, path, payload=None):
    body = json.dumps(payload).encode() if payload is not None else None
    req = Request(BASE + path, data=body, method=method,
                  headers={"Content-Type": "application/json"})
    try:
        with OPENER.open(req, timeout=8) as response:
            data = response.read()
            return response.status, json.loads(data) if data else None
    except HTTPError as error:
        return error.code, json.load(error)


def wait_ready():
    deadline = monotonic() + 30
    while monotonic() < deadline:
        try:
            if send("GET", "/health")[0] == 200:
                return
        except (URLError, ConnectionError):
            pass
        sleep(0.5)
    raise RuntimeError("API did not become ready")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--restart", action="store_true", help="Restart only the Compose demo app")
    args = parser.parse_args()
    wait_ready()
    prefix = "demo-" + uuid4().hex[:10]
    ids = [prefix + "-" + str(i) for i in range(12)]
    missing = prefix + "-missing"
    base = {"source": "synthetic.json", "status": "confirmed", "sha256": "ad" * 32}
    assert send("POST", "/verifications", {**base, "id": "invalid id"})[0] == 400
    assert send("POST", "/batch", {"ids": ["a"] * 33})[0] == 400
    assert send("GET", "/verifications/" + missing)[0] == 404
    with ThreadPoolExecutor(max_workers=12) as threads:
        statuses = list(threads.map(lambda item: send(
            "POST", "/verifications", {**base, "id": item}
        )[0], ids))
    assert statuses == [201] * len(ids), statuses
    assert send("POST", "/verifications", {**base, "id": ids[0]})[0] == 409
    code, body = send("PUT", "/verifications/" + ids[0], {**base, "status": "failed"})
    assert code == 200 and body["status"] == "failed"
    code, body = send("POST", "/batch", {"ids": [ids[1], missing, ids[0], ids[1]]})
    assert code == 200
    assert [x["id"] for x in body["results"]] == [ids[1], missing, ids[0], ids[1]]
    assert [x["status"] for x in body["results"]] == ["found", "missing", "found", "found"]
    assert body["results"][2]["data"]["status"] == "failed"
    assert send("DELETE", "/verifications/" + ids[-1])[0] == 204
    assert send("GET", "/verifications/" + ids[-1])[0] == 404
    if args.restart:
        subprocess.run(["docker", "compose", "-p", "api-go-centaurus", "restart", "api"], check=True)
        wait_ready()
        code, body = send("GET", "/verifications/" + ids[0])
        assert code == 200 and body["data"]["status"] == "failed", (code, body)
    public = {
        "environment": "Docker Compose, PostgreSQL local",
        "parallel_creates": statuses,
        "invalid_input": 400, "missing": 404, "duplicate": 409, "update": 200, "delete": 204,
        "batch_in_input_order": True,
        "batch_results": ["found", "missing", "found", "found"],
        "persisted_after_api_restart": args.restart,
    }
    args.output.write_text(json.dumps(public, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(public, indent=2))


if __name__ == "__main__":
    main()
